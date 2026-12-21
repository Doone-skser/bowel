#!/usr/bin/env python3
"""Builds the website from site/ into build/site/: every page in English at
its own address (/, /features/, /download/, /skins/, /packs/), and the same pages in
Traditional Chinese under /zh-tw/, Japanese under /ja/ and Korean under /ko/.

The pages are written in English, and mark what is translated:
  <t>…</t>        text, which may hold inline markup (<code>, <a>, <b>)
  t-alt="…"       an attribute (t-alt, t-aria-label, t-content, …)
  <!--part:nav--> site/_parts/nav.html, and so on: what every page shares
  <!--alternates--> the page's hreflang links, made here
  <!--langs-->    the language menu's links to this page in each language
  data-page="features/"  a nav link, marked as the current page on that page
Links between the pages are written from the root (href="/download/#linux")
and each language's pages link to their own.

Traditional Chinese, Japanese and Korean are in scripts/site-i18n.json, keyed
by the English: {"English": {"zh-Hant": "…", "ja": "…", "ko": "…"}}. The
build stops at a string the table lacks, and at one no page has any more.
`python3 scripts/build-site.py --missing` lists every string the table lacks,
and --draft builds with those strings left in English.

The documentation under /en/docs/ (and the Chinese at /docs/) is made from
docs/ by the Fumadocs app in docs-site/ (site_docs.py runs it), which needs
Node.js: the version in docs-site/.nvmrc, and its packages as
package-lock.json pins them. To build the whole site into build/site/:

    python3 scripts/build-site.py            # --no-docs for the pages alone

To serve the result: python3 -m http.server -d build/site.
"""
import json
import re
import shutil
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SRC = ROOT / "site"
OUT = ROOT / "build" / "site"
TABLE = ROOT / "scripts" / "site-i18n.json"
SITE = "https://bowel.dev/"

# Each language: its directory, its <html lang>, its Open Graph locale, its
# name in itself, and the language its screenshots and link card are in (the
# app names its languages so: shots/home-ja.webp, og-ja.png). The app has no
# Korean, so the Korean pages show the English screenshots.
LANGS = {
    "en": {"dir": "", "html": "en", "og": "en_US", "name": "English", "shots": "en"},
    "zh-Hant": {"dir": "zh-tw/", "html": "zh-TW", "og": "zh_TW", "name": "繁體中文", "shots": "zh-Hant"},
    "ja": {"dir": "ja/", "html": "ja", "og": "ja_JP", "name": "日本語", "shots": "ja"},
    "ko": {"dir": "ko/", "html": "ko", "og": "ko_KR", "name": "한국어", "shots": "en"},
}
SOURCE = "en"

# The pages, as their directory under a language's: site/<page>index.html.
PAGES = ["", "features/", "download/", "skins/", "packs/"]

# Addresses the site had before, sent on to where their page is now: English
# used to live under /en/.
MOVED = {"en/" + p: p for p in PAGES}

T_TEXT = re.compile(r"<t>(.*?)</t>", re.S)
T_ATTR = re.compile(r'\st-([\w-]+)="([^"]*)"')
PART = re.compile(r"<!--part:([\w-]+)-->")
PAGE_LINK = re.compile(r'href="/((?:%s)?(?:#[^"]*)?)"' % "|".join(re.escape(p) for p in PAGES if p))
NAV_PAGE = re.compile(r'(<a\b[^>]*?)\sdata-page="([^"]*)"')
SHOT = re.compile(r"-en(-dark)?\.webp")
HTML_TAG = re.compile(r'<html lang="en">')
LOCALE = re.compile(r'<meta property="og:type"')
LEFT = re.compile(r"</?t>|\st-[\w-]+=|<!--(?:part:|alternates|langs|lang-name)")


def key(s):
    """A string as the table holds it: its spaces and line breaks made single spaces."""
    return " ".join(s.split())


class Table:
    """site-i18n.json, remembering which strings the pages asked for and which it lacks."""

    def __init__(self):
        self.rows = json.loads(TABLE.read_text(encoding="utf-8"))
        self.used = set()
        self.missing = {}

    def __call__(self, en, lang):
        k = key(en)
        self.used.add(k)
        if lang == SOURCE:
            return k
        row = self.rows.get(k)
        if row is None or not row.get(lang):
            self.missing.setdefault(k, []).append(lang)
            return k
        return row[lang]

    def unused(self):
        return [k for k in self.rows if k not in self.used]


def parts(html):
    def one(m):
        f = SRC / "_parts" / (m.group(1) + ".html")
        if not f.exists():
            sys.exit("build-site: no site/_parts/%s.html" % m.group(1))
        return f.read_text(encoding="utf-8")
    return PART.sub(one, html)


def url(lang, page):
    return "/" + LANGS[lang]["dir"] + page


def render(html, page, lang, tr):
    info = LANGS[lang]
    html = parts(html)

    # The links to this page in every language: hreflang in the head, the menu in the nav.
    alts = "".join('<link rel="alternate" hreflang="%s" href="%s%s%s">\n' % (v["html"], SITE, v["dir"], page) for v in LANGS.values())
    alts += '<link rel="alternate" hreflang="x-default" href="%s%s">\n' % (SITE, page)
    html = html.replace("<!--alternates-->\n", alts)
    menu = "".join('<a href="%s" hreflang="%s" lang="%s"%s>%s</a>' % (
        url(l, page), v["html"], v["html"], ' aria-current="page"' if l == lang else "", v["name"]) for l, v in LANGS.items())
    html = html.replace("<!--langs-->", menu).replace("<!--lang-name-->", info["name"])
    html = NAV_PAGE.sub(lambda m: m.group(1) + (' aria-current="page"' if m.group(2) == page else ""), html)

    html = T_TEXT.sub(lambda m: tr(m.group(1), lang), html)
    html = T_ATTR.sub(lambda m: ' %s="%s"' % (m.group(1), tr(m.group(2), lang)), html)

    # Links between the pages stay in this language; the page says where it is.
    html = PAGE_LINK.sub(lambda m: 'href="/%s%s"' % (info["dir"], m.group(1)), html)
    html = html.replace('"%s%s"' % (SITE, page), '"%s%s%s"' % (SITE, info["dir"], page))
    html = html.replace("og-en.png", "og-%s.png" % info["shots"])
    html = SHOT.sub(lambda m: "-%s%s.webp" % (info["shots"], m.group(1) or ""), html)
    html, n = HTML_TAG.subn('<html lang="%s">' % info["html"], html)
    if n != 1:
        sys.exit("build-site: site/%sindex.html has no <html lang=\"en\">" % page)
    locales = '<meta property="og:locale" content="%s">\n' % info["og"]
    locales += "".join('<meta property="og:locale:alternate" content="%s">\n' % v["og"] for v in LANGS.values() if v["og"] != info["og"])
    html, n = LOCALE.subn(lambda m: locales + m.group(0), html, count=1)
    if n != 1:
        sys.exit("build-site: site/%sindex.html has no og:type to put the locales before" % page)

    left = LEFT.search(html)
    if left:
        sys.exit("build-site: the %s %s page still has markup for the build: %s" % (lang, page or "home", left.group(0)))
    for f in set(re.findall(r'"/((?:shots/|og-)[^"]+\.(?:webp|png))"', html) + re.findall(re.escape(SITE) + r'((?:shots/|og-)[^"]+)', html)):
        if not (SRC / f).exists():
            sys.exit("build-site: the %s %s page shows site/%s, which does not exist" % (lang, page or "home", f))
    return html


def sitemap():
    rows = ""
    for page in PAGES:
        for v in LANGS.values():
            rows += "  <url>\n    <loc>%s%s%s</loc>\n" % (SITE, v["dir"], page)
            rows += "".join('    <xhtml:link rel="alternate" hreflang="%s" href="%s%s%s"/>\n' % (w["html"], SITE, w["dir"], page) for w in LANGS.values())
            rows += '    <xhtml:link rel="alternate" hreflang="x-default" href="%s%s"/>\n' % (SITE, page)
            rows += "  </url>\n"
    return ('<?xml version="1.0" encoding="UTF-8"?>\n'
            '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">\n'
            + rows + "</urlset>\n")


def moved(to):
    return ('<!DOCTYPE html>\n<html lang="en">\n<meta charset="utf-8">\n<title>Bowel</title>\n'
            '<link rel="canonical" href="%s%s">\n<meta name="robots" content="noindex">\n'
            '<meta http-equiv="refresh" content="0; url=/%s">\n'
            '<p><a href="/%s">bowel.dev/%s</a></p>\n' % (SITE, to, to, to, to))


def main():
    tr = Table()
    pages = {}
    for page in PAGES:
        src = (SRC / page / "index.html").read_text(encoding="utf-8")
        for lang in LANGS:
            pages[(page, lang)] = render(src, page, lang, tr)
    if tr.missing and "--draft" in sys.argv:  # to look at the pages before the table is done
        print("build-site: %d strings untranslated, shown in English" % len(tr.missing), file=sys.stderr)
    elif tr.missing:
        if "--missing" in sys.argv:
            print(json.dumps({k: {l: "" for l in ls} for k, ls in tr.missing.items()}, ensure_ascii=False, indent=2))
            sys.exit(1)
        sys.exit("build-site: site-i18n.json lacks %d strings (--missing lists them), the first: %s %s"
                 % (len(tr.missing), ",".join(next(iter(tr.missing.values()))), next(iter(tr.missing))))
    if tr.unused() and "--draft" not in sys.argv:
        sys.exit("build-site: site-i18n.json has strings no page has any more: %s" % "; ".join(tr.unused()))
    if "--missing" in sys.argv:
        print("site-i18n.json has every string")
        return

    import site_docs  # only now: it is not needed to list what the table lacks

    if OUT.exists():
        shutil.rmtree(OUT)
    shutil.copytree(SRC, OUT, ignore=shutil.ignore_patterns("_parts", ".DS_Store"))
    for (page, lang), html in pages.items():
        d = OUT / LANGS[lang]["dir"] / page
        d.mkdir(parents=True, exist_ok=True)
        (d / "index.html").write_text(html, encoding="utf-8")
    for old, new in MOVED.items():
        d = OUT / old
        d.mkdir(parents=True, exist_ok=True)
        (d / "index.html").write_text(moved(new), encoding="utf-8")
    (OUT / "sitemap.xml").write_text(sitemap(), encoding="utf-8")
    if "--no-docs" in sys.argv:  # the pages alone, without Node.js
        print("built %s (no docs)" % OUT.relative_to(ROOT))
        return
    site_docs.build(OUT)
    print("built %s" % OUT.relative_to(ROOT))


if __name__ == "__main__":
    main()

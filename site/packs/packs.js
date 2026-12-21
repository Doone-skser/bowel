// Draws the route groups and services from /packs/index.json (internal/pack's
// Index), /packs/contents.json and /packs/shipped.json, what comes with Bowel
// (both internal/pack/cmd/packindex), all published by
// .github/workflows/pages.yml. The page's own words are in index.html; the few
// this script writes are below, per language.
//
// Packs are contributed: everything read from one goes in as text, and only
// its https addresses become links.
(function () {
  "use strict";
  var LANG = { "zh-TW": "zh-Hant", ja: "ja", ko: "ko" }[document.documentElement.lang] || "en";
  var WORDS = {
    en: { sep: ", ", own: "Comes with Bowel", rest: "{a} and {n} more", inGroup: "In {g}", details: "Details", hide: "Hide details", fail: "Couldn't load the packs. Try again later.", empty: "There are no packs yet.", none: "No pack matches.", all: "All", open: "Open in Bowel", copy: "Copy link", copied: "Copied", noCopy: "Couldn't copy", file: "View file", home: "Website", group: "Route group", needs: "Needs Bowel {v} or later", by: "By {a}", sites: "Sites", apps: "Apps", sets: "Rule sets", more: "Show all {n}", less: "Show fewer", noList: "Couldn't load what this pack contains. View its file instead.",
      nSites: ["{n} site", "{n} sites"], nApps: ["{n} app", "{n} apps"], nSets: ["{n} rule set", "{n} rule sets"], nServices: ["{n} service", "{n} services"] },
    "zh-Hant": { sep: "、", own: "Bowel 自帶", rest: "{a} 等 {n} 個", inGroup: "在「{g}」裡", details: "詳細內容", hide: "收合", fail: "讀不到服務包，請稍後再試。", empty: "還沒有服務包。", none: "沒有符合的服務包。", all: "全部", open: "在 Bowel 中開啟", copy: "複製連結", copied: "已複製", noCopy: "無法複製", file: "查看檔案", home: "網站", group: "路由組", needs: "需要 Bowel {v} 或更新", by: "作者 {a}", sites: "網站", apps: "App", sets: "規則集", more: "顯示全部 {n} 個", less: "收合", noList: "讀不到這個服務包的內容，請直接查看檔案。",
      nSites: ["{n} 個網站"], nApps: ["{n} 個 App"], nSets: ["{n} 個規則集"], nServices: ["{n} 個服務"] },
    ja: { sep: "、", own: "Bowel に内蔵", rest: "{a} ほか {n} 件", inGroup: "「{g}」内", details: "詳細", hide: "閉じる", fail: "パックを読み込めません。しばらくしてからもう一度お試しください。", empty: "パックはまだありません。", none: "一致するパックはありません。", all: "すべて", open: "Bowel で開く", copy: "リンクをコピー", copied: "コピーしました", noCopy: "コピーできません", file: "ファイルを見る", home: "Web サイト", group: "ルートグループ", needs: "Bowel {v} 以降が必要", by: "作者 {a}", sites: "サイト", apps: "アプリ", sets: "ルールセット", more: "{n} 件すべて表示", less: "折りたたむ", noList: "このパックの内容を読み込めません。ファイルをご覧ください。",
      nSites: ["サイト {n}"], nApps: ["アプリ {n}"], nSets: ["ルールセット {n}"], nServices: ["サービス {n}"] },
    ko: { sep: ", ", own: "Bowel에 포함", rest: "{a} 외 {n}개", inGroup: "{g}에 포함", details: "자세히", hide: "접기", fail: "팩을 불러오지 못했습니다. 잠시 후 다시 시도하세요.", empty: "아직 팩이 없습니다.", none: "일치하는 팩이 없습니다.", all: "전체", open: "Bowel에서 열기", copy: "링크 복사", copied: "복사됨", noCopy: "복사하지 못함", file: "파일 보기", home: "웹사이트", group: "라우트 그룹", needs: "Bowel {v} 이상 필요", by: "만든 사람 {a}", sites: "사이트", apps: "앱", sets: "규칙 세트", more: "{n}개 모두 보기", less: "접기", noList: "이 팩의 내용을 불러오지 못했습니다. 파일을 확인하세요.",
      nSites: ["사이트 {n}개"], nApps: ["앱 {n}개"], nSets: ["규칙 세트 {n}개"], nServices: ["서비스 {n}개"] }
  }[LANG];
  var PLATFORMS = [["macos", "macOS"], ["windows", "Windows"], ["linux", "Linux"], ["android", "Android"]];
  var BASE = location.origin + "/packs/";
  var ID = /^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$/;
  // A pack may list 500 sites: a card shows the first few until asked.
  var FEW = 12;
  // How many of a group's services its card names.
  var NAMED = 6;

  var status = document.querySelector(".gallery-status");
  var parts = { group: document.getElementById("groups"), service: document.getElementById("services") };
  var search = document.querySelector(".pack-search");
  var packs = [];
  var contents = {};

  function own(o, k) { return Object.prototype.hasOwnProperty.call(o, k) ? o[k] : undefined; }
  // As internal/pack's Text.In falls back: the language, English, Chinese.
  function text(m) { return (m && (m[LANG] || m.en || m.zh)) || ""; }
  function count(forms, n) { return (n === 1 ? forms[0] : forms[forms.length - 1]).replace("{n}", n); }
  function el(name, cls, txt) {
    var e = document.createElement(name);
    if (cls) e.className = cls;
    if (txt != null) e.textContent = txt;
    return e;
  }
  function button(cls, txt, click) {
    var b = el("button", cls, txt);
    b.type = "button";
    b.addEventListener("click", click);
    return b;
  }
  // ref is an address as a URL when it is an https one, else null.
  function https(ref) {
    try {
      var u = new URL(ref);
      return u.protocol === "https:" && !u.username && !u.password ? u : null;
    } catch (e) { return null; }
  }
  function link(cls, txt, href) {
    var a = el("a", cls, txt);
    a.href = href;
    a.rel = "nofollow noopener";
    return a;
  }
  function say(s) {
    status.textContent = s;
    status.hidden = false;
    parts.group.hidden = parts.service.hidden = true;
  }
  // The address of a pack's published file. On any other host than this site
  // the index would be wrong: such a pack isn't listed.
  function fileOf(p) {
    try {
      var u = new URL(p.file, BASE);
      return u.href.indexOf(BASE + "files/") === 0 ? u.href : "";
    } catch (e) { return ""; }
  }

  // row is a line of what a pack takes: what they are, and each one. Apps
  // have a line for each platform, under one heading.
  function row(dl, name, platform, items) {
    if (name) dl.appendChild(el("dt", "", name));
    var dd = el("dd");
    if (platform) dd.appendChild(el("span", "pack-os", platform));
    items.forEach(function (it, i) {
      it.hidden = items.length > FEW + 3 && i >= FEW;
      dd.appendChild(it);
    });
    if (items.length > FEW + 3) {
      var open = false;
      var more = button("pack-more", WORDS.more.replace("{n}", items.length), function () {
        open = !open;
        items.forEach(function (it, i) { it.hidden = !open && i >= FEW; });
        more.textContent = open ? WORDS.less : WORDS.more.replace("{n}", items.length);
        more.setAttribute("aria-expanded", String(open));
      });
      more.setAttribute("aria-expanded", "false");
      dd.appendChild(more);
    }
    dl.appendChild(dd);
  }
  function word(s) { return el("code", "", s); }

  // takes is everything one service takes.
  function takes(sv) {
    var dl = el("dl", "pack-takes");
    if ((sv.sites || []).length) row(dl, WORDS.sites, "", sv.sites.map(word));
    var heading = WORDS.apps;
    PLATFORMS.forEach(function (pl) {
      var apps = (sv.apps || {})[pl[0]] || [];
      if (!apps.length) return;
      row(dl, heading, pl[1], apps.map(word));
      heading = "";
    });
    // The host is what says whose rules these are: it comes first, in ink.
    var sets = (sv.rulesets || []).map(https).filter(Boolean);
    if (sets.length) {
      row(dl, WORDS.sets, "", sets.map(function (u) {
        var a = link("pack-set", null, u.href);
        a.appendChild(el("b", "", u.host));
        a.appendChild(document.createTextNode(u.pathname + u.search));
        return a;
      }));
    }
    return dl;
  }

  // What is opened and copied: a pack's file, or for what comes with Bowel,
  // its card here, which the app knows (internal/pack/shipped.go). Always the
  // English page's address: the app knows no other.
  function address(p) { return p.own ? BASE + "#" + p.id : fileOf(p); }

  // summary is what a card says before it is opened: a group's services by
  // name, a service's note or the group it comes in.
  function summary(p) {
    if (p.kind !== "group") return text(p.notes) || (p.home ? WORDS.inGroup.replace("{g}", function () { return text(p.home.names); }) : "");
    var names = p.list.map(function (sv) { return text(sv.names); }).filter(Boolean);
    if (names.length <= NAMED + 1) return names.join(WORDS.sep);
    var few = names.slice(0, NAMED).join(WORDS.sep);
    return WORDS.rest.replace("{n}", LANG !== "zh-Hant" ? names.length - NAMED : names.length).replace("{a}", function () { return few; });
  }

  // body is the rest, drawn when the card is first opened.
  function body(p) {
    var box = el("div", "pack-list");
    if (p.kind === "group" && text(p.notes)) box.appendChild(el("p", "pack-nolist", text(p.notes)));
    if (p.list.length) {
      var all = el("div", p.kind === "group" ? "pack-services" : "");
      p.list.forEach(function (sv) {
        var one = el("div");
        if (p.kind === "group") one.appendChild(el("h4", "", text(sv.names)));
        one.appendChild(takes(sv));
        all.appendChild(one);
      });
      box.appendChild(all);
    } else {
      box.appendChild(el("p", "pack-nolist", WORDS.noList));
    }
    var bits = [p.own ? WORDS.own : WORDS.by.replace("{a}", function () { return p.author || "?"; })];
    if (!p.own) bits.push("v" + p.version);
    if (p.minApp) bits.push(WORDS.needs.replace("{v}", function () { return p.minApp; }));
    box.appendChild(el("p", "gallery-meta", bits.join(" · ")));

    var links = el("div", "pack-actions");
    var timer;
    var copy = button("btn line sm", WORDS.copy, function () {
      var done = function (s) {
        copy.textContent = s;
        clearTimeout(timer);
        timer = setTimeout(function () { copy.textContent = WORDS.copy; }, 1600);
      };
      if (!navigator.clipboard) return done(WORDS.noCopy);
      navigator.clipboard.writeText(address(p)).then(function () { done(WORDS.copied); }, function () { done(WORDS.noCopy); });
    });
    copy.setAttribute("aria-live", "polite");
    links.appendChild(copy);
    if (!p.own) links.appendChild(link("pack-link", WORDS.file, fileOf(p)));
    var home = p.homepage && https(p.homepage);
    if (home) links.appendChild(link("pack-link", WORDS.home, home.href));
    box.appendChild(links);
    return box;
  }

  function card(p) {
    var c = el("article", "pack-card");
    c.id = p.id;
    var head = el("div", "pack-head");
    var words = el("div", "pack-words");
    var name = el("h3", "", text(p.names) || p.id);
    if (p.kind === "group") name.appendChild(el("span", "pack-n", count(WORDS.nServices, p.list.length || p.services || 0)));
    words.appendChild(name);
    if (summary(p)) words.appendChild(el("p", "gallery-note", summary(p)));
    head.appendChild(words);
    // bowel://add-pack brings up Bowel's import panel, which asks before
    // anything is added (internal/provider/addlink.go).
    var open = link("btn dark sm", WORDS.open, "bowel://add-pack?url=" + encodeURIComponent(address(p)));
    open.setAttribute("aria-label", WORDS.open + ": " + (text(p.names) || p.id));
    c.appendChild(head);
    var foot = el("div", "pack-foot");
    foot.appendChild(open);
    var more = button("pack-more", WORDS.details, function () {
      var box = c.querySelector(".pack-list");
      if (!box) { box = body(p); box.hidden = true; c.appendChild(box); }
      box.hidden = !box.hidden;
      c.classList.toggle("open", !box.hidden);
      more.textContent = box.hidden ? WORDS.details : WORDS.hide;
      more.setAttribute("aria-expanded", String(!box.hidden));
    });
    more.setAttribute("aria-expanded", "false");
    foot.appendChild(more);
    c.appendChild(foot);
    return c;
  }

  // What a search looks in: names and notes in every language, tags, sites and apps.
  // A group is found by its services, too.
  function hay(p) {
    var out = [p.id, p.author || ""];
    function names(m) { Object.keys(m || {}).forEach(function (l) { out.push(m[l]); }); }
    names(p.names);
    names(p.notes);
    out = out.concat(p.tags || []);
    p.list.forEach(function (sv) {
      names(sv.names);
      out = out.concat(sv.sites || []);
      Object.keys(sv.apps || {}).forEach(function (pl) { out = out.concat(sv.apps[pl]); });
    });
    return out.join("\n").toLowerCase();
  }

  function draw() {
    var words = search.value.toLowerCase().split(/\s+/).filter(Boolean);
    var any = false;
    ["group", "service"].forEach(function (kind) {
      var shown = packs.filter(function (p) {
        return p.kind === kind && words.every(function (w) { return p.hay.indexOf(w) >= 0; });
      });
      var grid = parts[kind].querySelector(".pack-grid");
      grid.textContent = "";
      shown.forEach(function (p) { grid.appendChild(card(p)); });
      parts[kind].hidden = !shown.length;
      any = any || shown.length > 0;
    });
    if (!any) return say(WORDS.none);
    status.hidden = true;
  }

  function get(name) {
    return fetch(BASE + name, { cache: "no-cache" }).then(function (r) {
      if (!r.ok) throw new Error(r.status);
      return r.json();
    });
  }
  // What comes with Bowel as a pack: a group holds its services by id.
  function shipped(got) {
    var by = {};
    var list = (got.packs || []).filter(function (p) { return ID.test(p.id); });
    list.forEach(function (p) { by[p.id] = p; p.own = true; p.minApp = got.minApp; });
    list.forEach(function (p) {
      p.list = p.kind === "group" ? (p.services || []).map(function (id) { return own(by, id); }).filter(Boolean) : [p];
      if (p.kind === "group") p.list.forEach(function (sv) { sv.home = p; });
    });
    return list;
  }
  // Without the contents the packs still show, with the index's counts.
  Promise.all([get("index.json"), get("contents.json").catch(function () { return {}; }), get("shipped.json").catch(function () { return {}; })])
    .then(function (got) {
      contents = got[1] || {};
      packs = (got[0].packs || []).filter(function (p) { return ID.test(p.id) && fileOf(p); });
      packs.forEach(function (p) {
        p.kind = p.kind === "group" ? "group" : "service";
        p.list = own(contents, p.file) || [];
      });
      // Groups: Bowel's own first. Services: the packs, which add something, first.
      var theirs = shipped(got[2] || {});
      var kind = function (k) { return function (p) { return p.kind === k; }; };
      packs = theirs.filter(kind("group")).concat(packs.filter(kind("group")), packs.filter(kind("service")), theirs.filter(kind("service")));
      if (!packs.length) return say(WORDS.empty);
      packs.forEach(function (p) { p.hay = hay(p); });
      search.parentNode.hidden = false;
      search.addEventListener("input", draw);
      draw();
      var at = location.hash && packs.some(function (p) { return p.id === location.hash.slice(1); });
      if (at) location.replace(location.hash); // again, now that the card is there: scrolls to it and marks it
    })
    .catch(function () { say(WORDS.fail); });
})();

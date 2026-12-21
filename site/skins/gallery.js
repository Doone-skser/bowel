// Draws the skin gallery from /skins/index.json (internal/skingallery's
// Index, published by .github/workflows/pages.yml). The page's own words
// are in index.html; the few this script writes are below, per language.
(function () {
  "use strict";
  var LANG = { "zh-TW": "zh-Hant", ja: "ja", ko: "ko" }[document.documentElement.lang] || "en";
  var WORDS = {
    en: { fail: "Couldn't read the gallery. Try again later.", empty: "The gallery has no skins yet.", all: "All", open: "Open in Bowel", noApp: "No Bowel yet?", get: "Get Bowel", needs: "Needs Bowel {v} or later", by: "By {a}", dark: "Dark only", light: "Light only", noPreview: "No preview yet", builtin: "Built in", community: "Community" },
    "zh-Hant": { fail: "讀不到主題庫，請稍後再試。", empty: "主題庫裡還沒有主題。", all: "全部", open: "在 Bowel 中開啟", noApp: "還沒裝 Bowel？", get: "下載 Bowel", needs: "需要 Bowel {v} 或更新", by: "作者 {a}", dark: "只有深色", light: "只有淺色", noPreview: "還沒有預覽", builtin: "內建", community: "社群" },
    ja: { fail: "ギャラリーを読み込めません。しばらくしてからもう一度お試しください。", empty: "ギャラリーにはまだスキンがありません。", all: "すべて", open: "Bowel で開く", noApp: "Bowel をまだお持ちでない？", get: "Bowel を入手", needs: "Bowel {v} 以降が必要", by: "作者 {a}", dark: "ダークのみ", light: "ライトのみ", noPreview: "プレビューはまだありません", builtin: "内蔵", community: "コミュニティ" },
    ko: { fail: "갤러리를 불러오지 못했습니다. 잠시 후 다시 시도하세요.", empty: "갤러리에 아직 스킨이 없습니다.", all: "전체", open: "Bowel에서 열기", noApp: "아직 Bowel이 없나요?", get: "Bowel 받기", needs: "Bowel {v} 이상 필요", by: "만든 사람 {a}", dark: "다크 전용", light: "라이트 전용", noPreview: "미리보기 없음", builtin: "기본 제공", community: "커뮤니티" }
  }[LANG];
  // Tag words as the page's language says them; others show as written.
  var TAGS = {
    "zh-Hant": { dark: "暗色系", light: "淺色系", terminal: "終端", warm: "暖色", cool: "冷色", quiet: "素淨", sky: "天空", print: "印刷", seasonal: "節日", animated: "會動", retro: "復古", minimal: "極簡", bright: "明快", soft: "柔和", technical: "工程", grid: "網格", glow: "霓光", ink: "水墨", glaze: "釉色", mural: "壁畫", scifi: "科幻", flat: "扁平", mecha: "機甲", mono: "單色", racing: "賽車", industrial: "工業", "default": "預設" },
    ja: { dark: "ダーク系", light: "ライト系", terminal: "ターミナル", warm: "暖色", cool: "寒色", quiet: "落ち着き", sky: "空", print: "印刷", seasonal: "季節", animated: "動く", retro: "レトロ", minimal: "ミニマル", bright: "明るい", soft: "やわらか", technical: "製図", grid: "グリッド", glow: "発光", ink: "水墨", glaze: "釉薬", mural: "壁画", scifi: "SF", flat: "フラット", mecha: "メカ", mono: "モノクロ", racing: "レーシング", industrial: "インダストリアル", "default": "標準" },
    ko: { dark: "어두운 톤", light: "밝은 톤", terminal: "터미널", warm: "따뜻한", cool: "차가운", quiet: "차분한", sky: "하늘", print: "인쇄", seasonal: "시즌", animated: "움직임", retro: "레트로", minimal: "미니멀", bright: "밝은", soft: "부드러운", technical: "제도", grid: "그리드", glow: "네온", ink: "수묵", glaze: "유약", mural: "벽화", scifi: "SF", flat: "플랫", mecha: "메카", mono: "모노", racing: "레이싱", industrial: "인더스트리얼", "default": "기본" },
    en: { dark: "Dark-toned", light: "Light-toned", terminal: "Terminal", warm: "Warm", cool: "Cool", quiet: "Quiet", sky: "Sky", print: "Print", seasonal: "Seasonal", animated: "Animated", retro: "Retro", minimal: "Minimal", bright: "Bright", soft: "Soft", technical: "Technical", grid: "Grid", glow: "Glow", ink: "Ink", glaze: "Glaze", mural: "Mural", scifi: "Sci-fi", flat: "Flat", mecha: "Mecha", mono: "Mono", racing: "Racing", industrial: "Industrial", "default": "Default" }
  }[LANG];
  // The packs the app has built in (skin_pack.go's builtinSkins); the rest came from the community.
  var BUILTIN = ["paper", "broadsheet", "phosphor", "neon", "blueprint", "sakura", "shanshui", "celadon", "dunhuang",
    "dusk", "aurora", "obsidian", "riso", "mrrobot", "machine", "samaritan", "christmas"];
  function tagName(t) { return TAGS[t] || t; }
  var BASE = "/skins/";
  // The download page, in the page's language.
  var HOME = { en: "/", "zh-Hant": "/zh-tw/", ja: "/ja/", ko: "/ko/" }[LANG] + "download/";

  var status = document.querySelector(".gallery-status");
  var grid = document.querySelector(".gallery-grid");
  var tagsBox = document.querySelector(".gallery-tags");
  var look = document.documentElement.dataset.theme === "dark" ? "dark" : "light";
  var tag = "";
  var packs = [];

  function text(m) {
    if (!m) return "";
    return m[LANG] || m.en || m["zh-Hant"] || m.zh || "";
  }
  function el(name, cls, txt) {
    var e = document.createElement(name);
    if (cls) e.className = cls;
    if (txt != null) e.textContent = txt;
    return e;
  }
  function say(s) {
    status.textContent = s;
    status.hidden = false;
    grid.hidden = true;
  }

  function ref(p, surface) {
    var other = look === "dark" ? "light" : "dark";
    var r = p.previews && (p.previews[surface + "-" + look] || p.previews[surface + "-" + other]);
    return r ? new URL(r, location.origin + BASE).href : "";
  }

  // The cover, as Entry.Cover picks it: the app's home page wearing the
  // pack, else an older index's window. It is the only image shown.
  function preview(p) {
    return ref(p, "app") || ref(p, "window");
  }

  function card(p) {
    var c = el("article", "gallery-card");
    c.id = p.id;
    c.style.setProperty("--a", p.accent || "var(--accent)");
    var shot = el("div", "gallery-shot");
    var src = preview(p);
    if (src) {
      var img = el("img");
      img.src = src;
      img.alt = "";
      img.loading = "lazy";
      img.decoding = "async";
      shot.appendChild(img);
    } else {
      shot.appendChild(el("span", "gallery-noshot", WORDS.noPreview));
    }
    c.appendChild(shot);
    var head = el("div", "gallery-name");
    head.appendChild(el("i"));
    head.appendChild(el("h3", "", text(p.names)));
    var own = BUILTIN.indexOf(p.id) >= 0;
    head.appendChild(el("span", "gallery-kind" + (own ? "" : " community"), own ? WORDS.builtin : WORDS.community));
    head.appendChild(el("span", "gallery-ver", "v" + p.version));
    c.appendChild(head);
    var note = text(p.notes);
    if (note) c.appendChild(el("p", "gallery-note", note));
    var meta = el("p", "gallery-meta");
    var bits = [];
    if (p.author) bits.push(WORDS.by.replace("{a}", p.author));
    if (p.dark && !p.light) bits.push(WORDS.dark);
    if (p.light && !p.dark) bits.push(WORDS.light);
    if (p.minApp) bits.push(WORDS.needs.replace("{v}", p.minApp));
    meta.textContent = bits.join(" · ");
    c.appendChild(meta);
    if (p.tags && p.tags.length) {
      var t = el("p", "gallery-cardtags");
      p.tags.forEach(function (x) {
        var b = el("button", "", tagName(x));
        b.type = "button";
        b.setAttribute("aria-pressed", String(x === tag));
        b.addEventListener("click", function () { pick(x === tag ? "" : x, true); });
        t.appendChild(b);
      });
      c.appendChild(t);
    }
    // bowel://skin/<id> brings up Bowel, which shows the skin and asks
    // before it downloads it (ui_link.go).
    var links = el("p", "gallery-actions");
    var open = el("a", "btn dark sm", WORDS.open);
    open.href = "bowel://skin/" + encodeURIComponent(p.id);
    links.appendChild(open);
    var get = el("span", "gallery-get", WORDS.noApp + " ");
    var getLink = el("a", "", WORDS.get);
    getLink.href = HOME;
    get.appendChild(getLink);
    links.appendChild(get);
    c.appendChild(links);
    return c;
  }

  function draw() {
    grid.textContent = "";
    var shown = packs.filter(function (p) { return !tag || (p.tags || []).indexOf(tag) >= 0; });
    shown.forEach(function (p) { grid.appendChild(card(p)); });
    status.hidden = true;
    grid.hidden = false;
  }

  // pick filters by t ("" for all); from a card, it brings the grid's top into view.
  function pick(t, scroll) {
    tag = t;
    drawTags();
    draw();
    if (scroll) tagsBox.scrollIntoView({ block: "nearest", behavior: "smooth" });
  }

  // The chips are the tags at least two packs share, most used first: a tag
  // of one pack would filter down to that pack. A card's own tags filter too,
  // and the one picked from a card shows as a chip while it is picked.
  function drawTags() {
    var all = {};
    packs.forEach(function (p) { (p.tags || []).forEach(function (t) { all[t] = (all[t] || 0) + 1; }); });
    var names = Object.keys(all).filter(function (t) { return all[t] >= 2 || t === tag; });
    names.sort(function (a, b) { return all[b] - all[a] || (a < b ? -1 : 1); });
    tagsBox.textContent = "";
    [""].concat(names).forEach(function (t) {
      var b = el("button", "", t ? tagName(t) : WORDS.all);
      b.type = "button";
      b.appendChild(el("span", "n", String(t ? all[t] : packs.length)));
      b.setAttribute("aria-pressed", String(t === tag));
      b.addEventListener("click", function () { pick(t, false); });
      tagsBox.appendChild(b);
    });
    tagsBox.hidden = names.length === 0;
  }

  document.querySelectorAll(".gallery-look button").forEach(function (b) {
    b.setAttribute("aria-pressed", String(b.dataset.look === look));
    b.addEventListener("click", function () {
      look = b.dataset.look;
      document.querySelectorAll(".gallery-look button").forEach(function (x) { x.setAttribute("aria-pressed", String(x === b)); });
      if (packs.length) draw();
    });
  });

  fetch(BASE + "index.json", { cache: "no-cache" })
    .then(function (r) { if (!r.ok) throw new Error(r.status); return r.json(); })
    .then(function (idx) {
      packs = (idx.packs || []).filter(function (p) { return /^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$/.test(p.id); });
      if (!packs.length) return say(WORDS.empty);
      document.querySelectorAll(".gallery-count").forEach(function (c) { c.textContent = String(packs.length); });
      drawTags();
      draw();
      if (location.hash) {
        var t = document.getElementById(location.hash.slice(1));
        if (t) t.scrollIntoView();
      }
    })
    .catch(function () { say(WORDS.fail); });
})();

// bowel.dev: light and dark with the screenshots to match, the skin showcase, the
// skin wall, downloads for the visitor's platform, the star count, copy
// buttons and a little entrance motion.
(function () {
  var root = document.documentElement;
  var dark = window.matchMedia("(prefers-color-scheme: dark)");
  var isDark = function () { return root.dataset.theme === "dark"; };
  var still = window.matchMedia("(prefers-reduced-motion: reduce)");
  // The screenshots are in the app's languages; the app has no Korean, so
  // the Korean pages show the English ones (scripts/build-site.py).
  var lang = { "zh-TW": "zh-Hant", ja: "ja" }[root.lang] || "en";
  var shot = function (name) { return "/shots/" + name + ".webp"; };

  // Every <img data-shot="name"> shows shots/name-<lang>[-dark].webp in the
  // page's theme. data-dark="1" keeps it dark, data-flip takes the other theme.
  function shots() {
    document.querySelectorAll("img[data-shot]").forEach(function (img) {
      var d = img.dataset.dark === "1" || ("flip" in img.dataset ? !isDark() : isDark());
      var src = shot(img.dataset.shot + "-" + lang + (d ? "-dark" : ""));
      if (img.getAttribute("src") !== src) img.src = src;
    });
  }
  shots();

  // The theme: the system's until the visitor picks one in the nav.
  function setTheme(name) {
    root.dataset.theme = name;
    document.querySelector('meta[name="theme-color"]').content = name === "dark" ? "#131211" : "#f6f4ef";
    shots();
  }
  function picked() {
    try { var t = localStorage.getItem("theme"); return t === "light" || t === "dark" ? t : ""; } catch (e) { return ""; }
  }
  document.querySelectorAll("[data-theme-toggle]").forEach(function (b) {
    b.addEventListener("click", function () {
      var name = isDark() ? "light" : "dark";
      try { localStorage.setItem("theme", name); } catch (e) {}
      setTheme(name);
    });
  });
  dark.addEventListener("change", function () { if (!picked()) setTheme(dark.matches ? "dark" : "light"); });
  // Picked in another tab, or in the docs.
  window.addEventListener("storage", function (e) {
    if (e.key === "theme") setTheme(picked() || (dark.matches ? "dark" : "light"));
  });

  // Menus close on a click outside them and on Escape.
  var menus = document.querySelectorAll("details.lang, details.menu, details.dl-more");
  document.addEventListener("click", function (e) {
    menus.forEach(function (m) { if (m.open && !m.contains(e.target)) m.open = false; });
  });
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape") menus.forEach(function (m) { m.open = false; });
  });

  // Copy buttons.
  document.addEventListener("click", function (e) {
    var b = e.target.closest(".copy-btn");
    if (!b) return;
    navigator.clipboard.writeText(b.dataset.copy).then(function () {
      b.classList.add("done");
      setTimeout(function () { b.classList.remove("done"); }, 1400);
    });
  });

  // The visitor's platform.
  var ua = navigator.userAgent;
  var os = /Android/i.test(ua) ? "android" : /iPhone|iPad|iPod/i.test(ua) ? "" : /Windows/i.test(ua) ? "windows" :
    /Mac/i.test(ua) ? "macos" : /Linux|X11|CrOS/i.test(ua) ? "linux" : "";
  // The big download buttons name it, and go straight to its file where
  // there is one file to take; Linux goes to its commands.
  var direct = { macos: "dmg", windows: "exe-amd64", android: "apk" };
  document.querySelectorAll("a[data-get]").forEach(function (a) {
    if (!os) return;
    a.querySelectorAll("[data-os]").forEach(function (s) { s.hidden = s.dataset.os !== os; });
    if (direct[os]) a.dataset.asset = direct[os];
    else a.href = a.getAttribute("href") + "#" + os;
  });

  // The download page: one platform at a time, the visitor's or the one the address names.
  var tabs = document.querySelectorAll(".get-tabs [data-os]");
  function platform(name, focus) {
    if (!document.getElementById(name)) return;
    tabs.forEach(function (b) { b.setAttribute("aria-selected", String(b.dataset.os === name)); });
    document.querySelectorAll(".get-panel").forEach(function (p) { p.hidden = p.id !== name; });
    if (focus) history.replaceState(null, "", "#" + name);
  }
  if (tabs.length) {
    tabs.forEach(function (b) { b.addEventListener("click", function () { platform(b.dataset.os, true); }); });
    var fromHash = function () { platform(location.hash.slice(1)); };
    window.addEventListener("hashchange", fromHash);
    platform(os || "macos");
    if (location.hash) { fromHash(); window.scrollTo(0, 0); }
  }

  // File names carry the version, so the links start at the release page
  // and move to the files once GitHub says what the latest release holds.
  var assets = {
    "dmg": /-arm64\.dmg$/, "dmg-amd64": /-amd64\.dmg$/, "apk": /-android-arm64\.apk$/, "apk-armv7": /-android-armv7\.apk$/,
    "exe-amd64": /^bowel-setup-.*-amd64\.exe$/, "exe-arm64": /^bowel-setup-.*-arm64\.exe$/,
    "deb-amd64": /_amd64\.deb$/, "deb-arm64": /_arm64\.deb$/,
    "rpm-amd64": /\.x86_64\.rpm$/, "rpm-arm64": /\.aarch64\.rpm$/,
    "tgz-amd64": /-linux-amd64\.tar\.gz$/, "tgz-arm64": /-linux-arm64\.tar\.gz$/
  };
  var base = "https://github.com/21stware/bowel/releases/download/";
  function release(rel) {
    if (!rel || !Array.isArray(rel.files)) return;
    document.querySelectorAll("a[data-asset]").forEach(function (a) {
      var re = assets[a.dataset.asset];
      var f = re && rel.files.find(function (f) { return re.test(f.name) && String(f.url).indexOf(base) === 0; });
      if (f) a.href = f.url;
    });
    if (/^v[\d.]+$/.test(rel.tag)) {
      document.querySelectorAll(".ver").forEach(function (v) { v.textContent = rel.tag; });
      document.querySelectorAll("[data-release]").forEach(function (v) { v.hidden = false; });
    }
  }
  function cachedFetch(key, url, pick, use) {
    var v = null;
    try { v = JSON.parse(sessionStorage.getItem(key)); } catch (e) {}
    if (v != null) return use(v);
    if (!window.fetch) return;
    fetch(url, { headers: { Accept: "application/vnd.github+json" } })
      .then(function (r) { return r.ok ? r.json() : Promise.reject(); })
      .then(function (j) {
        v = pick(j);
        use(v);
        try { sessionStorage.setItem(key, JSON.stringify(v)); } catch (e) {}
      })
      .catch(function () {});
  }
  cachedFetch("bowel-release", "https://api.github.com/repos/21stware/bowel/releases/latest", function (j) {
    return { tag: j.tag_name, files: j.assets.map(function (a) { return { name: a.name, url: a.browser_download_url }; }) };
  }, release);

  // Star buttons and the home page's number show the repository's stars.
  cachedFetch("bowel-stars", "https://api.github.com/repos/21stware/bowel", function (j) { return j.stargazers_count; }, function (n) {
    if (typeof n !== "number" || !(n >= 0)) return;
    var short = n >= 1000 ? (n / 1000).toFixed(n >= 10000 ? 0 : 1).replace(/\.0$/, "") + "k" : String(n);
    document.querySelectorAll(".star-n").forEach(function (b) { b.textContent = short; b.hidden = false; });
    document.querySelectorAll(".star-c").forEach(function (b) { b.textContent = n.toLocaleString(root.lang); });
  });

  // The skin showcases: the window wears the skin picked below it, and
  // the stage takes the skin's accent. The play button walks through them.
  document.querySelectorAll(".stage-win").forEach(function (win) {
    var box = win.closest("section");
    var stage = win.closest(".stage");
    var buttons = box.querySelectorAll(".skin-strip [data-skin]");
    var play = box.querySelector("[data-play]");
    var front = win.querySelector("img");
    var back = win.querySelectorAll("img")[1];
    var current = "paper";
    var timer = null;
    function src(id) {
      return shot("skin-" + id + "-" + lang);
    }
    function show(id) {
      current = id;
      buttons.forEach(function (b) {
        var on = b.dataset.skin === id;
        b.setAttribute("aria-pressed", String(on));
        if (on) stage.style.setProperty("--a", b.style.getPropertyValue("--a"));
      });
      box.querySelectorAll("[data-note]").forEach(function (n) { n.hidden = n.dataset.note !== id; });
      var next = src(id);
      if (front.getAttribute("src") === next) return;
      // The new picture fades in over the old, then takes its place.
      var img = new Image();
      img.src = next;
      img.decode().catch(function () {}).then(function () {
        if (current !== id) return;
        back.src = next;
        win.classList.add("swap");
        setTimeout(function () {
          if (current !== id) return;
          front.src = next;
          win.classList.remove("swap");
        }, 380);
      });
    }
    function stop() {
      clearInterval(timer);
      timer = null;
      if (play) setPlaying(false);
    }
    function setPlaying(on) {
      play.setAttribute("aria-pressed", String(on));
      play.querySelector(".i-play").style.display = on ? "none" : "";
      play.querySelector(".i-pause").style.display = on ? "" : "none";
    }
    function start() {
      if (timer) return;
      if (play) setPlaying(true);
      timer = setInterval(function () {
        var ids = Array.prototype.map.call(buttons, function (b) { return b.dataset.skin; });
        show(ids[(ids.indexOf(current) + 1) % ids.length]);
      }, 3200);
    }
    buttons.forEach(function (b) {
      b.addEventListener("click", function () { stop(); show(b.dataset.skin); });
      b.addEventListener("pointerenter", function () { new Image().src = src(b.dataset.skin); }, { once: true });
    });
    if (play) play.addEventListener("click", function () { timer ? stop() : start(); });
    // It plays by itself once in view, unless the visitor asked for less motion.
    if (!still.matches && "IntersectionObserver" in window) {
      var seen = false;
      new IntersectionObserver(function (es) {
        es.forEach(function (e) {
          if (e.isIntersecting && !seen) { seen = true; setTimeout(start, 1200); }
          if (!e.isIntersecting && timer) { clearInterval(timer); timer = null; seen = false; if (play) setPlaying(false); }
        });
      }, { threshold: 0.5 }).observe(win);
    }
  });

  // The skin wall loops: each row is shown twice, the copy hidden from screen readers.
  document.querySelectorAll(".wall-row").forEach(function (row) {
    Array.prototype.slice.call(row.children).forEach(function (c) {
      var d = c.cloneNode(true);
      d.setAttribute("aria-hidden", "true");
      d.tabIndex = -1;
      row.appendChild(d);
    });
  });

  // The features page's tabs follow the section in view.
  var sub = document.querySelectorAll(".subnav a");
  if (sub.length) {
    var secs = Array.prototype.map.call(sub, function (a) { return document.querySelector(a.getAttribute("href")); });
    var follow = function () {
      var at = 0;
      secs.forEach(function (s, i) { if (s && s.getBoundingClientRect().top < window.innerHeight * 0.4) at = i; });
      sub.forEach(function (a, i) { a.classList.toggle("on", i === at); });
    };
    window.addEventListener("scroll", follow, { passive: true });
    follow();
  }

  // The nav gets a hairline once the page scrolls, and on the home page its own
  // Download once the one in the first screen is gone.
  var nav = document.querySelector(".nav");
  var heroGet = document.querySelector(".hero .dl");
  var onScroll = function () {
    nav.classList.toggle("scrolled", window.scrollY > 8);
    if (heroGet) nav.classList.toggle("past", heroGet.getBoundingClientRect().bottom < 64);
  };
  window.addEventListener("scroll", onScroll, { passive: true });
  onScroll();

  // Sections rise in as they come into view.
  if ("IntersectionObserver" in window) {
    var io = new IntersectionObserver(function (es) {
      es.forEach(function (e) { if (e.isIntersecting) { e.target.classList.add("in"); io.unobserve(e.target); } });
    }, { rootMargin: "0px 0px -8% 0px" });
    document.querySelectorAll(".sec-head, .facts, .tile, .plat, .feat, .agents .wrap > *, .cell, .step, .box, .how li, .faq, .closing > *").forEach(function (el) {
      el.classList.add("reveal");
      io.observe(el);
    });
  }
})();

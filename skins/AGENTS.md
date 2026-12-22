# Writing a Bowel skin (for agents)

A skin is a folder, `<id>/`, holding one `skin.json` and the images it names. It is data, not code: the desktop and phone apps draw it with a small, fixed vocabulary of shapes. You need an installed Bowel and nothing else: no source code, no build.

`bowel skin guide` prints this page and `bowel skin guide schema` the JSON Schema of `skin.json`, which describes every field (read the `description`s; they are written for you). The full contract is [`docs/skin-format.md`](https://github.com/21stware/bowel/blob/main/docs/skin-format.md).

`bowel` below is the app's own program. When it isn't on the `PATH`: `/Applications/bowel.app/Contents/MacOS/bowel` on macOS, `/opt/bowel/bowel` from a Linux package, the installed `bowel.exe` on Windows.

## The loop

```sh
bowel skin new my-skin --from paper          # ./my-skin/, from any skin Bowel has (bowel skin list)
$EDITOR my-skin/skin.json
bowel skin check my-skin                     # one line per problem: path.to.field: message
bowel skin render my-skin --surface app --appearance light -o light.png
bowel skin render my-skin --surface app --appearance dark  -o dark.png
```

Then **look at the PNGs** (open them as images) and repeat. `check` passing doesn't mean the skin looks right: only the render tells you whether the garland hangs where you meant, or whether the map's hills cover the routes. Show them to the user before you put the skin on.

```sh
bowel skin use ./my-skin                     # puts it on in the running Bowel
bowel skin back                              # the skin before it
```

`use` copies the pack to the user's own skins (Settings → 皮肤 → 我的皮肤), where it stays after a restart. After another edit, run it again. Bowel asks the user before an agent's change goes through, unless they set it otherwise; a refusal is theirs to make, so don't retry it.

To change a skin the user already has, start from it: `new <new-id> --from <its id>`. A built-in or downloaded skin keeps its id, so yours needs another. One of the user's own can be edited in place: `bowel skin export <id>`, edit, `use` again. Keep the credit of what you build on.

**Over MCP**, with no shell, the same steps are `get_skin_guide`, `list_skins`, `read_skin`, `preview_skin` (answers with the PNGs) and `use_skin`. The last two take a whole `skin.json` as `skin`, so you need no files; a skin with images needs a folder, as `path`.

More of `render`:

- `--surface window|map|card|adorn`: each surface separately. `adorn` draws the controls that `adorn` decorates.
- `--size 1280x800`: try a small window (`--size 760x520`) too. Below 700 DIPs wide nothing moves.
- `--only <id>`: one layer or item by its `id`, to find what draws what.
- `--time 3.2`, `--phase 5`: where `frames` layers are in time, and which twinkle step.

A person writing by hand can also use Settings → 皮肤 → 从文件夹载入 (Load from folder): it redraws on every save, shows the first problem next to the pack's name, and lasts until Bowel quits.

## Submitting it to the gallery

Only when the user asks. On their own computer a skin needs nobody's approval; the gallery at bowel.dev/skins/ is public and reviewed.

```sh
bowel skin submit my-skin                    # an id of the user's own skins, or a folder
```

It checks the pack, draws both appearances, shows the user what will be published and as whom, and asks them, whatever they let agents do otherwise: in a dialog in Bowel when you run it, at the terminal when they do. Then it opens a pull request with their signed-in GitHub CLI (`gh`), forking the repository if needed; nothing is cloned. Run it again to update the open pull request. Without `gh` it says where to upload the folder by hand.

In a copy of the repository, packs live in `skins/<id>/`, and a pull request is an ordinary one. There, `go run ./internal/skingallery/cmd/skinindex -check` checks every pack as CI does. `skins/christmas/skin.json` uses nearly every feature; `skins/paper/skin.json` is the smallest real pack.

## Before you submit

- `id` is the folder's name: `[a-z0-9-]`, 2–32 characters. It never changes once published.
- `version` is semver. **Raise it with every change**, or installed copies never update.
- `minApp` is the oldest Bowel that draws it right: `0.5.0` unless you use something newer.
- `names` and `notes` in `zh` and `en` at least; `ja` and `zh-Hant` too if you can.
- `author` and `license` (an SPDX id: `MIT`, `CC-BY-4.0`, …) for the pack and any images.
- `tags`: a few lowercase words people filter by (`seasonal`, `warm`, `cool`, `dark`, `animated`, `quiet`, `retro`).
- Look at both renders, light and dark, and at a small window.

CI checks the pack and posts light and dark previews on the pull request.

## Worked snippets

Each block marked `json skin` below is a whole `skin.json`; each marked `json patch` is a set of top-level keys to put into a skin such as paper's. `internal/skingallery/agents_test.go` checks all of them against the schema, so they stay right.

### 1. A palette-only skin

Most of a skin's character is its palette. This one is nothing else: no `surfaces`, no `adorn`. Contrast on `paper` must be at least 7:1 for `ink`, 4.5:1 for `ink2`, 3:1 for `mute` and for each route color.

```json skin
{
  "format": 1,
  "id": "matcha",
  "version": "1.0.0",
  "minApp": "0.5.0",
  "author": "you",
  "license": "MIT",
  "names": { "zh": "抹茶", "en": "Matcha", "ja": "抹茶", "zh-Hant": "抹茶" },
  "notes": { "zh": "米白纸面与抹茶绿", "en": "Rice paper and matcha green" },
  "tags": ["quiet", "warm"],
  "accent": "#7FB069",
  "look": { "font": "sans", "display": "serif", "round": 1.2 },
  "light": {
    "paper": "#f3f1e6", "paper2": "#ebe8da", "card": "#f8f7ef", "sheet": "#fbfaf4",
    "ink": "#17201a", "ink2": "#3a463c", "mute": "#7a7f6c", "faint": "#cfcdbb",
    "hair": "#17201a@0.11", "hair2": "#17201a@0.06", "hover": "#17201a@0.035",
    "signal": "#c2412b", "good": "#2f7d4f", "warn": "#b07d0f",
    "route": { "default": "#2f7d4f", "ai": "#6b4fb0", "media": "#c2416b", "dev": "#0f8a9e", "direct": "#8c8a7c" },
    "glow": null
  },
  "dark": {
    "paper": "#141a16", "paper2": "#19201b", "card": "#1d2520", "sheet": "#212a24",
    "ink": "#eef2e8", "ink2": "#c9d2c4", "mute": "#8a9585", "faint": "#3d4a40",
    "hair": "#eef2e8@0.11", "hair2": "#eef2e8@0.06", "hover": "#eef2e8@0.04",
    "signal": "#ff6a50", "good": "#7ccf96", "warn": "#f0b040",
    "route": { "default": "#7ccf96", "ai": "#a98cff", "media": "#ff7aa0", "dev": "#4fd2e3", "direct": "#7c867a" },
    "glow": null
  }
}
```

A dark-only skin leaves out `light` (and the other way round); the app then keeps that appearance.

### 2. A texture: `grid` and `dots`

Textures go in a `static` layer of `surfaces.window`: baked once per size, so they cost nothing per frame. Keep them faint; they sit under every word of the interface. Use palette tokens with alpha so the texture follows light and dark by itself.

```json patch
{
  "surfaces": {
    "window": {
      "layers": [
        { "id": "paper-grid", "motion": "static", "items": [
          { "kind": "grid", "step": 24, "width": 1, "color": "$hair@0.6",
            "major": { "every": 4, "color": "$hair" } }
        ] },
        { "id": "halftone", "motion": "static", "when": { "minWidth": 700 }, "items": [
          { "kind": "group", "at": ["70%", 0], "items": [
            { "kind": "dots", "step": 9, "r": 1.1, "angle": 45, "color": "$ink@0.05" }
          ] },
          { "kind": "vignette", "color": "#000000@0.06", "from": 0.6 }
        ] }
      ]
    }
  }
}
```

### 3. A scatter

`scatter` places `count` copies by hash, the same on every platform and in every frame. Inside it, `rand` gives each copy its own value, `pick` cycles through a list, and `twinkle` makes an alpha flicker (only in a `twinkle` layer).

```json patch
{
  "surfaces": {
    "window": {
      "layers": [
        { "id": "stars", "motion": "twinkle", "when": { "dark": true },
          "scale": { "by": "width", "ref": 1000, "max": 1 },
          "items": [
            { "kind": "scatter", "count": 24, "seed": 7,
              "region": { "rect": ["40%", "4%", "98%", "30%"] },
              "item": { "kind": "circle", "r": { "rand": [0.6, 1.8] },
                        "fill": { "pick": ["#ffffff", "#fff1c2", "#cfe3ff"] },
                        "alpha": { "twinkle": [0.2, 0.9] } } }
          ] }
      ]
    }
  },
  "motion": { "twinkle": 900 }
}
```

For a texture that should look as dense on a phone as on a wide window, give `density` (DIP² of the region per copy) instead of `count`: `{ "kind": "scatter", "density": 45000, "seed": 100, "item": … }`. Without `region` it covers the whole area. `{ "blink": [1, 0] }` is an alpha that switches on and off each twinkle step, like a cursor.

### 4. A symbol

A drawing used more than once is a symbol: define it once in `symbols`, place it with `use`. Parameters (`params`) have defaults and are read as `"$param.name"`. `unit` is the symbol's natural size, so `"scale": "%max 5"` makes it 5% of the window's larger side.

```json patch
{
  "symbols": {
    "leaf": {
      "unit": 40,
      "params": { "color": { "light": "#5f8f4e", "dark": "#3f6b35" } },
      "items": [
        { "kind": "path", "d": "M0 0C12 -10 26 -12 40 -6C26 2 12 6 0 0Z", "fill": "$param.color" },
        { "kind": "path", "d": "M2 -1Q20 -6 36 -6", "stroke": "#ffffff@0.35", "width": 1, "cap": "round" }
      ]
    }
  },
  "surfaces": {
    "window": {
      "layers": [
        { "id": "leaves", "motion": "static", "items": [
          { "kind": "use", "symbol": "leaf", "at": ["96%", "88%"], "scale": "%max 5", "rotate": -150, "alpha": 0.5 },
          { "kind": "use", "symbol": "leaf", "at": ["92%", "94%"], "scale": "%max 3.5", "rotate": -120, "alpha": 0.4,
            "params": { "color": "#9cbf7a" } }
        ] }
      ]
    }
  }
}
```

### 5. A seasonal skin, modeled on Christmas

Christmas is the pattern for a festive skin: a warm palette, a garland along the top (`along` a `catenary`), lights that `twinkle`, something falling (`particles` in a `frames` layer), and a scene on the map. This one is a Lunar New Year skin with lanterns. Note the `when`s: the garland is desktop only (the phone has no title bar to hang it from), and the lights' glow is stronger in the dark.

```json skin
{
  "format": 1,
  "id": "lantern",
  "version": "1.0.0",
  "minApp": "0.5.0",
  "author": "you",
  "license": "MIT",
  "names": { "zh": "灯笼", "en": "Lanterns", "ja": "提灯", "zh-Hant": "燈籠" },
  "notes": { "zh": "朱红、金色与一串灯笼", "en": "Vermilion, gold and a string of lanterns" },
  "tags": ["seasonal", "warm", "animated"],
  "accent": "#D23A2A",
  "look": { "font": "sans", "display": "serif", "round": 1 },
  "motion": { "twinkle": 1100 },
  "colors": {
    "gold": { "light": "#c08a1e", "dark": "#f2c45a" },
    "lacquer": "#c8321f"
  },
  "light": {
    "paper": "#faf3e8", "paper2": "#f2e6d3", "card": "#fdf8f0", "sheet": "#fefbf6",
    "ink": "#22140f", "ink2": "#4a3329", "mute": "#8c7564", "faint": "#e0cdb6",
    "hair": "#6e2c14@0.13", "hair2": "#6e2c14@0.07", "hover": "#6e2c14@0.04",
    "signal": "#c4261f", "good": "#2a7a4a", "warn": "#a8740f",
    "route": { "default": "#b8321f", "ai": "#6a4fa6", "media": "#c2416b", "dev": "#a8740f", "direct": "#928272" },
    "glow": null
  },
  "dark": {
    "paper": "#1c0d0b", "paper2": "#251210", "card": "#2a1512", "sheet": "#301815",
    "ink": "#fbefe0", "ink2": "#e8d2bd", "mute": "#b09484", "faint": "#4e2e26",
    "hair": "#f2c45a@0.16", "hair2": "#f2c45a@0.07", "hover": "#f2c45a@0.05",
    "signal": "#ff6a5c", "good": "#8fe0a8", "warn": "#f2c45a",
    "route": { "default": "#ffb347", "ai": "#c9a8ff", "media": "#ff6b5e", "dev": "#6fd8c4", "direct": "#9c8576" },
    "glow": "#ffb347@0.5"
  },
  "symbols": {
    "lantern": {
      "params": { "color": "$lacquer" },
      "items": [
        { "kind": "line", "at": [0, 0], "to": [0, 6], "width": 1, "color": "$gold" },
        { "kind": "rect", "at": [-4, 5], "size": [8, 3], "radius": 1, "fill": "$gold" },
        { "kind": "path", "d": "M-9 14C-9 8 9 8 9 14L9 22C9 28 -9 28 -9 22Z", "fill": "$param.color" },
        { "kind": "path", "d": "M-3 9Q-5 18 -3 27M3 9Q5 18 3 27", "stroke": "#000000@0.15", "width": 0.8 },
        { "kind": "rect", "at": [-4, 26], "size": [8, 3], "radius": 1, "fill": "$gold" },
        { "kind": "line", "at": [0, 29], "to": [0, 36], "width": 1.2, "color": "$gold", "cap": "round" }
      ]
    }
  },
  "surfaces": {
    "window": {
      "layers": [
        { "id": "warmth", "motion": "static", "items": [
          { "kind": "glow", "at": ["60%", 0], "r": "%max 45", "color": "#ffb347@0.18", "when": { "dark": true } },
          { "kind": "glow", "at": ["60%", 0], "r": "%max 45", "color": "#ffd59a@0.25", "when": { "dark": false } }
        ] },
        { "id": "lanterns", "motion": "twinkle", "when": { "platform": "desktop" },
          "scale": { "by": "width", "ref": 1000, "max": 1 },
          "items": [
            { "kind": "along",
              "curve": { "catenary": { "through": [["37%", 3], ["53%", 3], ["69%", 3]], "sag": 17 } },
              "count": 3, "from": 0.25, "to": 0.75,
              "item": { "kind": "group", "items": [
                { "kind": "glow", "at": [0, 18], "r": { "light": 16, "dark": 24 }, "color": "#ff7a3c",
                  "alpha": { "light": { "twinkle": [0.15, 0.3] }, "dark": { "twinkle": [0.35, 0.7] } } },
                { "kind": "use", "symbol": "lantern", "params": { "color": { "pick": ["#c8321f", "#d9472b", "#b52a1a"] } } }
              ] } }
          ] },
        { "id": "petals", "motion": "frames", "items": [
          { "kind": "particles", "density": 9000, "shapes": ["petal"], "size": [1.5, 3.5],
            "speed": [8, 26], "sway": [8, 18], "fall": "down", "spin": 0.6,
            "color": { "light": "#d9472b", "dark": "#ff8a5c" },
            "alpha": { "light": [0.2, 0.5], "dark": [0.25, 0.6] }, "fps": 20 }
        ] }
      ]
    },
    "map": {
      "minSize": [520, 320],
      "layers": [
        { "id": "hills", "motion": "static", "items": [
          { "kind": "ridge", "edge": "bottom", "points": [[0.2, 30], [0.5, 14], [0.8, 26], [1, 34]],
            "fill": { "light": "#efdcc4", "dark": "#2a1512" } },
          { "kind": "text", "at": ["8%", "100% - 24"], "text": { "zh": "新春快乐", "en": "Happy New Year" },
            "face": "serif", "size": 16, "color": "$gold@0.7" }
        ] }
      ]
    }
  },
  "adorn": {
    "primary-button": [
      { "kind": "group", "clip": "self", "items": [
        { "kind": "rect", "at": ["100% - 10", 0], "size": [4, "100%"], "fill": "$gold" }
      ] }
    ]
  }
}
```

## Budgets

The checker refuses a pack over these:

- `skin.json` at most 256 KB; the whole pack at most 2 MB; each image at most 1 MB and 2048 px on a side.
- At most 4,000 primitives in a `static` layer and 600 in a `twinkle` layer, after `scatter` and `along` are expanded at a 1440×900 window.
- `particles`: `density` at least 1500 (about 860 particles at 1440×900).
- At most 2 `frames` layers per surface, at most 30 `fps`.
- Files: `skin.json`, PNG, WebP and SVG images, and optionally `README.md` and `LICENSE`. Nothing else.

## Common mistakes

| Mistake | What to do |
|---|---|
| `"calc(50% + 6px)"`, `"50%+6px"` | Positions are `"50% + 6"`: a percentage, plus or minus DIPs. No units, no `calc`. |
| `"#fff"` | Colors are `#rrggbb` or `#rrggbbaa`. For alpha, `"#ffffff@0.5"` or `"$ink@0.5"`. |
| `"$hair@1.5"` | An alpha is 0–1. |
| `{ "twinkle": … }` in a `static` layer | Twinkling needs `"motion": "twinkle"`; `swing` and `particles` need `"motion": "frames"`. |
| `rand` or `pick` outside `scatter`/`along` | They vary per copy; outside, there is one copy. Write the number. |
| A color named `ink`, `paper`, `route` in `colors` | Those are palette tokens. Pick another name. |
| `"$param.color"` outside a symbol | `$param` only means something inside `symbols`. |
| `ink` too light on `paper` | `ink` needs 7:1, `ink2` 4.5:1, `mute` and route colors 3:1. `bowel skin check` prints the ratio. |
| A garland across the top on phones | Add `"when": { "platform": "desktop" }`; use `"tabBar": false` for things on the bottom edge. |
| Huge `scatter` counts | Count primitives: 30 copies of a 9-shape symbol is 270. Twinkle layers stop at 600. |
| An SVG with `<script>`, `<foreignObject>`, `onload=` or a remote `href` | Refused. Packs are as safe as an image; draw with paths instead. |
| An image path like `../x.png` or `https://…` | Images come from the pack's own folder, by a relative path. |
| Changing the pack without raising `version` | Installed copies only update when `version` rises. |
| `id` other than the folder's name | They must be equal; the id never changes once published. |
| Fonts the system doesn't have | Use a preset (`sans`, `serif`, `mono`, `didot`, …) or a family list ending in `serif`, `sans-serif`, `monospace` or `system-ui`. Packs can't bring fonts. |

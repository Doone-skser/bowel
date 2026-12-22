# Skin packs

A skin is data, not code. Each skin is a folder, `skins/<id>/`, holding one `skin.json` and the images it names. The app, on the desktop, Android and iOS, reads the file and draws it with a small vocabulary of shapes. It ships a few packs built in (`go:embed`). The rest are downloaded from the gallery and can be installed and removed in the app, with no app release.

This page is the contract. The renderer, the checker and the gallery all follow it, and anyone writing a skin, an agent or a person, needs nothing else. `skins/christmas/skin.json` is the reference: it uses nearly every feature. `skins/paper/skin.json` is the smallest real pack.

## Changes

What the engines (`internal/skinpack`, and the Flutter app's before MyGo drew the phone too) settled while porting the built-in skins. Where this list and the sections below disagree, this list wins.

Conventions the spec left open:

- `rand`: copy `i`'s value for a `rand` field is `hash(seed + i·7919 + 101·slot)`, where `slot` counts the copied item's `rand` fields from 1, depth first, in JSON order. `pick` with `rand: true` uses slot 0, so every pick of one copy agrees. An `along` without `seed` uses 0.
- A point `scatter` rejects from a polygon region is tried again with `+1000·attempt` (and `+40` for y), up to 32 times.
- A linear gradient's `angle` is in CSS degrees (0 is to the top, 90 to the right), across the shape's box.
- A `text` item's `at` is the top left of its line.
- `%` inside a group or a symbol is a share of the area's width or height, measured from the local origin.
- `width: 0` is a hairline, one device pixel. A `line`'s `to` is in the same frame as its `at`. `grain`'s `amount` is DIP² per speck.
- `{ "light": …, "dark": … }` is a theme value only with both keys and no others, so `when: { "dark": true }` is a condition, not a theme value.
- A layer's `scale` (`by`, `ref`) multiplies lengths at the layer's top level. A `group`, `use` or `path` takes it into its own frame, and lengths inside that frame aren't multiplied again. A percentage `scale` on an item is absolute, not multiplied: a path drawn in a 0–1 box with `"scale": ["100%", "100%"]` spans the area. On `use`, `"%max N"` is N% of the area's larger side divided by the symbol's `unit`.

Additions:

- Positions and sizes: `"%min N"`, N% of the area's smaller side, beside `"%max N"`. `ridge` `points` may give heights as `"%"` strings.
- `blink: [a, b]`: `a` on even twinkle phases, `b` on odd ones. Use it for alpha, in a `twinkle` layer (a terminal's cursor: `motion.twinkle` 530).
- `dots`: `center` and `reach`. A dot's radius is `r·(1 − d)²` at distance `d·reach` from `center`, and gone beyond it. Rows are staggered by half the pitch (halftone).
- `scatter`: `density`, DIP² of the region per copy. `count` is then the least number of copies.
- `along`: `every` is exact spacing from `from`, measured along the chord of each span.
- `when`: `maxWidth` (below it) and `minHeight`, beside `minWidth`.
- `rect`: `cut`, corners cut off at 45 degrees, one length or four (top left, top right, bottom right, bottom left), in place of `radius`. Its fill is a color or a linear gradient.
- `when`: `on` and `cell`, in `adorn` (below), and `maxHeight` (shorter than it). They need `minApp` 0.5.7.
- `adorn`: targets that a pack draws whole, in place of the app's own fill, border or mark: `cell`, `button`, `picked`, `exit`, `pill`, `switch-track`, `switch-knob`. See adorn below. They need `minApp` 0.5.7.
- `look.label`: a face for small caps labels (`mono`, …), as Machine and Samaritan use.

The checker:

- Route colors on paper: an error under 2.5:1 (2:1 for `direct`), a warning under 3:1.
- `particles`' `alpha` is the particles' own range, not the item's alpha.

How the desktop draws:

- Static layers are baked into a GPU bitmap, runs of them together, at the display's scale. Inside a bake, shapes are drawn in the bitmap's pixels, so a hairline stays one pixel. A static layer that draws more than 12 paths or texts is drawn each frame instead, because its masks may not all fit the atlas the frame shares, and a bake keeps whatever it missed. These are the paths of Christmas's garland, Sakura's petals and Celadon's crackle, which were never baked before either.
- A bake is drawn once more on the paint after it, for masks the atlas had no room for.

Tooling:

- `bowel skin render --surface app` and `app-map` draw the real main window wearing the pack. They are the gallery's covers. `bowel skin key` gives a preview cache key, built from the pack's files and `skinpack.EngineVersion`. See Tooling below.

Pack changes:

- `christmas`: the tinsel's dash is `[1, 2.2]`, as the desktop drew it. New layers `garland-mobile` and `bulbs-mobile` (`platform: mobile`, no layer `scale`) hang the garland from the top of the safe area across the right of a phone, where the page title leaves room. `stars` and `snowfall` scale with `min: 0.7`, so on a phone, about 400 DIPs wide, flakes and stars stay at 70% instead of 40%. A desktop window 700 DIPs or wider is unchanged. The bank keeps its 40%.

## Goals and limits

- **Declarative only.** A pack never runs code: no scripts, no shaders, no network, no fonts of its own. What it draws is built from the shapes below, and the engines draw them. A pack from the gallery is therefore as safe as an image.
- **Written by agents.** The format is plain JSON with a schema (`skins/schema.json`). Shapes use SVG path syntax that models already write well. Numbers can be fixed, random per instance (`rand`), or twinkling (`twinkle`), with no general expression language. `bowel skin check` and `bowel skin render` give an agent the loop it needs: validate, render a PNG, look, edit.
- **Same picture on both platforms.** A pack that renders on one engine renders on the other. A feature an engine lacks is an engine bug, not a pack choice. Visual equivalence is judged by screenshots, not by pixels.
- **Cheap.** Layers that don't move are baked into a bitmap once per size (today's `bake`). Moving layers are separate and repaint only themselves. The checker enforces budgets (below).

## The file

```jsonc
{
  "format": 1,                 // this spec's version; engines refuse a higher one
  "id": "christmas",           // [a-z0-9-], 2-32 chars, equal to the folder's name
  "version": "1.2.0",          // the pack's own semver; the gallery updates by it
  "minApp": "0.5.0",           // oldest Bowel that draws it right
  "author": "Bowel",
  "license": "MIT",
  "names": { "zh": "圣诞", "en": "Christmas", "ja": "クリスマス", "zh-Hant": "聖誕" },
  "notes": { "zh": "…", "en": "…", "ja": "…", "zh-Hant": "…" },
  "tags": ["seasonal", "warm"],
  "accent": "#C8302A",          // the theme color picking the skin sets (skinPick)
  "motion":  { "twinkle": 900 },// ms per twinkle step (see Motion)

  "look":    { … },             // faces, corners, manners: the same in light and dark
  "colors":  { … },             // the skin's own named colors
  "light":   { … },             // the light palette; leave out for a dark-only skin
  "dark":    { … },             // the dark palette; leave out for a light-only skin
  "symbols": { … },             // reusable drawings, used by name
  "surfaces":{ … },             // what is drawn over whole areas: the window, the map
  "adorn":   { … }              // what is drawn on certain controls
}
```

`names.zh` and `names.en` are required; a missing language falls back to English. Strings shown to people (`names`, `notes`, `text` items) are maps of language to text.

### look

```jsonc
"look": {
  "font": "sans",               // text face: a family list, or a preset (below)
  "display": "didot",           // big type's face
  "label": null,                // face of short Latin labels; null = font
  "round": 1.1,                 // multiplies every corner radius; 0 is square
  "caps": false,                // short Latin labels in capitals
  "pick": "",                   // how a chosen item shows: "" filled | "bracket" | "block"
  "tags": "",                   // small tags: "" tinted | "solid" | "outline"
  "marker": "",                 // the map's exit marker: "" ring | "box" | "cross"
  "console": false              // a terminal's manners (square switch, gray icons, …)
}
```

Face presets name what `skins.go` defines today: `sans`, `mono`, `plex`, `jost`, `serif`, `din`, `futura`, `rounded`, `didot`. Anything else is a comma-separated family list, as CSS writes it. It must end in a generic family (`serif`, `sans-serif`, `monospace`, `system-ui`), and the checker warns when no face in it is one the platforms are known to have. Only faces already on the system or bundled with Bowel can be used.

### colors

A color value is any of:

| Form | Meaning |
|---|---|
| `"#rrggbb"`, `"#rrggbbaa"` | a fixed color |
| `"#rrggbb@0.4"` | with alpha 0.4 (it multiplies any alpha already there) |
| `"$ink"`, `"$route.media"`, `"$snow@0.9"` | a palette token or a skin color, with optional alpha |
| `"$param.box"` | a symbol's parameter (see symbols) |
| `{ "light": …, "dark": … }` | one value for each palette |

`colors` names the skin's own colors, each a value from the table (usually the light/dark form). Its names must not clash with palette tokens:

```json
"colors": {
  "snow":  { "light": "#ffffff", "dark": "#eef4f7" },
  "shade": { "light": "#6e8ca5@0.4", "dark": "#8cafc8@0.35" },
  "gold":  { "light": "#c89a2e", "dark": "#f4c95d" }
}
```

The `{light, dark}` form is also allowed on any number or boolean in `surfaces`, `adorn` and `symbols`.

### light, dark

A palette has every token below. The apps compute `onAccent` and `accentLine` from the accent the user picks, so a palette doesn't set them.

```jsonc
"light": {
  "paper": "#f8f1e4", "paper2": "#efe3cc", "card": "#fcf7ee", "sheet": "#fdf9f2",
  "ink": "#1c2a20", "ink2": "#3d4a3e", "mute": "#8b826c", "faint": "#dccdb0",
  "hair": "#783c14@0.14", "hair2": "#783c14@0.07", "hover": "#783c14@0.04",
  "signal": "#c4261f", "good": "#1f6b43", "warn": "#b07d0f",
  "route": { "default": "#1f6b43", "ai": "#6a4fa6", "media": "#c4261f", "dev": "#b5821f", "direct": "#a99b84" },
  "glow": null                  // halo on big type and accent fills; null = none
}
```

The checker requires `ink` on `paper` at 7:1 or more, `ink2` at 4.5:1, `mute` at 3:1, and each route color at 3:1 on `paper`.

## Drawing

### Coordinates

Every drawing happens in a rectangle: the area of a surface, or a control's box in `adorn`. The origin is its top left, in DIPs.

A **length** is a number in DIPs, multiplied by the drawing's scale `k` (below). A **position** (an `x`, a `y`, or each half of an `at`) is one of:

- `120`: 120·k DIPs from the left (x) or top (y).
- `"37%"`: 37% of the rectangle's width (x) or height (y).
- `"100% - 38"`, `"50% + 6"`: a percentage plus or minus DIPs·k. Nothing else is allowed in the string.
- `"%max 50"`: 50% of the rectangle's larger side. Use it for radii that should follow the window's size.

A **size** (`size: [w, h]`, `r`) takes a length or the same strings, so `"100%"` is the full width or height.

A layer's `scale` sets `k`:

```json
"scale": { "by": "width", "ref": 1000, "min": 0, "max": 1 }
```

This means `k = clamp(width / 1000, 0, 1)`, today's `min(1, r.W/1000)`. Leave it out and `k` is 1. Inside a group or a symbol, `scale` multiplies `k` further.

### Items

A layer, a group and a symbol each hold a list of items. Every item has a `kind` and may also have:

| Field | Meaning |
|---|---|
| `at` | `[x, y]`, where its local origin goes |
| `scale` | a number, `[sx, sy]`, or `"%max N"`: N% of the area's larger side divided by the symbol's `unit` (so a symbol drawn 100 units across, at `"%max 6.5"`, spans 6.5% of the window) |
| `rotate` | degrees, clockwise, about its origin |
| `alpha` | 0–1, multiplied into everything it draws |
| `when` | a condition (below); the item is skipped when false |
| `id` | a name for the checker's messages and for `render --only` |

Kinds:

| kind | Fields | Draws |
|---|---|---|
| `rect` | `size: [w, h]`, `radius`, `fill`, `stroke`, `width`, `origin` | a rectangle, its top left at `at` (`origin: "center"`: its center) |
| `circle` | `r`, `fill`, `stroke`, `width` | a circle centered at `at` |
| `path` | `d`, `fill`, `stroke`, `width`, `cap`, `join`, `dash: [on, off]` | an SVG path, `d` in local units (× scale) |
| `line` | `to: [x, y]`, `width`, `color`, `cap` | a straight stroke from `at` to `to`, at any angle |
| `glow` | `r`, `color` | a soft radial light: alpha at the center, 0.45× at 40%, 0 at `r` (today's `glowAt`) |
| `fill` | `fill` | fills the whole rectangle: a color or a gradient |
| `vignette` | `color`, `from` (default 0.55) | darkens the edges from `from` outward |
| `grid` | `step`, `width`, `color`, `major: {every, color}` | the blueprint grid |
| `lines` | `step`, `width`, `color`, `angle` | parallel lines (0 = scan lines) |
| `dots` | `step`, `r`, `color`, `angle` | a halftone screen |
| `grain` | `amount`, `color`, `seed` | fixed speckle (newsprint) |
| `image` | `src`, `size: [w, h]`, `fit` (`fill`, `contain`, `cover`, `tile`), `anchor` | a PNG, WebP or SVG from the pack's folder |
| `text` | `text` (a language map), `face`, `size`, `italic`, `weight`, `color`, `maxWidth` | a line of type |
| `group` | `items`, `clip` (`"self"` in adorn: the control's own shape) | a transformed list |
| `use` | `symbol`, `params` | a symbol, drawn here |
| `scatter` | `count`, `region`, `seed`, `item` | `count` copies of `item`, placed by hash in a region |
| `along` | `curve`, `every` or `count`, `from`, `to`, `item` | copies of `item` placed along a curve |
| `ridge` | `edge`, `points` or `depth`, `bumps`, `seed`, `fill`, `lift` | a soft, lumpy silhouette along an edge (snowbanks, hills) |
| `drift` | `depth`, `lumps`, `icicles`, `fill`, `shade` | snow lying on the top edge of a rounded box (adorn only) |
| `particles` | see below | a field of falling things, drawn on the GPU |

`fill` and `stroke` take a color or a gradient:

```json
{ "linear": { "angle": 90, "stops": [["#c9952c", 0], ["#f7dc86", 0.5], ["#c9952c", 1]] } }
{ "radial": { "center": [0.35, 0.3], "r": 1.6, "stops": [["#ffffff@0.8", 0], ["#ffffff@0", 0.3], ["#000000@0", 0.6], ["#000000@0.35", 1]] } }
```

A radial gradient's `center` is a fraction of the shape's bounding box, and its `r` is a multiple of half the box's smaller side.

### Varying values: `rand`, `pick`, `twinkle`, `swing`

Inside `scatter` and `along`, each copy has an index `i`. These values vary with it:

- `{ "rand": [a, b] }`: a + (b − a)·hash(seed + i·m + slot). Every field has its own slot, so the fields of one copy are independent. It is the same in every frame.
- `{ "pick": [v0, v1, …] }`: the values in turn, `v[i % n]`.
- `{ "pick": [...], "rand": true }`: a value chosen by hash.
- `{ "twinkle": [lo, hi] }`: lo + (hi − lo)·hash(i·17 + phase). `phase` steps every `motion.twinkle` (900 ms). This can only be used for alpha and color alpha. A layer that uses it repaints on each step, and holds at phase 0 when motion is off.
- `{ "swing": { "deg": 4, "period": 4.8, "phase": 1.3 } }`: `rotate` only, `deg·sin(2πt/period + phase)`. `phase` is in radians and may be `rand`. Only in a `frames` layer.

A varying value can stand anywhere a plain value can, including inside a color's `{light, dark}` form, or as a whole color (`{ "pick": ["#ff4a3d", …] }`). Two fields of the same copy that use `pick` get the same choice.

`hash` is the same function on every platform, and engines must match it bit for bit:

```
hash(i): x = uint32(i)*2654435761 ^ 0x9e3779b9; x ^= x>>15; x *= 2246822519; x ^= x>>13; return (x % 10000) / 10000
```

### scatter

```jsonc
{ "kind": "scatter", "count": 16, "seed": 40,
  "region": { "rect": ["38%", "9%", "98%", "31%"] },     // x0, y0, x1, y1
  // or "region": { "polygon": [[0,-104],[36,-8],[-36,-8]] }   (local units; placed uniformly inside)
  "item": { "kind": "use", "symbol": "star4", "scale": { "rand": [1.6, 4.6] },
            "params": { "color": "#fff1c2" }, "alpha": { "twinkle": [0.25, 0.85] } } }
```

Copy `i` sits at `(hash(seed+i), hash(seed+40+i))` within the region; a point that falls outside a polygon is tried again with the next hash.

### along

```jsonc
{ "kind": "along",
  "curve": { "catenary": { "from": ["37%", 3], "to": ["53%", 3], "sag": 15 } },
  // or "curve": { "d": "M0 0 Q 50 20 100 0" }
  "every": 3.6,               // a copy every 3.6·k DIPs; or "count": 9
  "from": 0, "to": 1,         // which part of the curve, 0–1 (e.g. 0.1–0.9 to skip the ends)
  "orient": false,            // true: turn each copy to the curve's direction
  "item": { … } }
```

A `catenary` is today's swag, `y = y0 + sag·4t(1 − t)`. It may also be given as `{ "through": [p0, p1, p2, …], "sag": 15 }`, a swag between each pair of neighboring points. Then `every`, `count`, `from` and `to` apply to each span, and the copy index `i` runs on across the spans, so `pick` and `twinkle` continue from one swag to the next.

### ridge

```jsonc
{ "kind": "ridge", "edge": "bottom", "seed": 300,
  "depth": [6, 28], "ease": "quad",      // grows from 6 to 28 along the edge, eased
  "bumps": 14, "rough": [5, 7],          // 14 quadratic humps, jittered up to 5/7 DIPs
  // or "points": [[0.19, 40], [0.42, 20], [0.78, 34], [1, 48]]  (fraction across, height): hills
  "lift": 3, "fill": "$shade" }
```

It fills from the edge to a soft silhouette. With `depth`, hump `j` of `bumps` ends at `t = j/bumps`, `depth(t)` DIPs from the edge, less `rough[0]·hash(seed+j)`. Its control point sits halfway along the hump and `rough[1]·hash(seed+40+j)` above that end. With `points`, the silhouette runs from the corner through each `(fraction, height)` with quadratic humps: each control point is halfway between its two ends in x, and 6 DIPs above the higher of them. `lift` raises the whole thing, so a shade can sit under a lighter copy of itself.

### drift (adorn only)

`drift` is snow lying on the control's top edge, as `capOfSnow` draws it. It is thickest along the straight part, thins down the rounded corners using the control's own radius, has lumps every `lumps` DIPs, and hangs `icicles: [min, max]` drips under the straight part. Its seed comes from the control's position, so it stays still from frame to frame. It may rise up to 8 DIPs above the control (`adorn.room`).

### particles

```jsonc
{ "kind": "particles", "density": 4200,   // one per 4200 DIP² of the area
  "shapes": ["dot", "star6"], "starAbove": 0.93,   // copies with depth > 0.93 are drawn as star6
  "size": [0.8, 2.7], "speed": [10, 44], "sway": [6, 16],
  "fall": "down",                          // down | up | left | right
  "spin": 0.3,                             // radians per second a star6 turns
  "color": { "light": "#7f9fb8", "dark": "#ffffff" },
  "alpha": { "light": [0.21, 0.6], "dark": [0.28, 0.8] },
  "fps": 20 }
```

Each particle has a hashed depth from 0 (far) to 1 (near). Size, speed, sway and alpha go from the first value to the second with depth, and size eases with depth². The shapes are fixed and drawn by the engine's own GPU program: `dot` (soft round), `star6` (a six-armed flake), `petal` and `square`. A pack can't add a shape.

### Conditions: `when`

```json
"when": { "dark": true, "minWidth": 700, "platform": "desktop", "tabBar": false, "motion": true }
```

All the given keys must hold. `platform` is `desktop` or `mobile`; neither holds for the `window` surface beside the navigation rail (tablets and TVs), which has no title bar to hang things from. `tabBar` is true where the area has a tab bar under it (the Flutter app drew its bank only where none was). `motion` holds when skins may move: the app is in front, the system doesn't ask for less motion, and 皮肤动效 is on.

### Symbols

```jsonc
"symbols": {
  "present": {
    "params": { "box": "#c4261f", "ribbon": "#f4c95d", "w": 34, "h": 30 },
    "items": [
      { "kind": "rect", "size": ["$param.w", "$param.h"], "radius": 2, "fill": "$param.box" },
      …
    ]
  }
}
```

`unit` (default 1) is the symbol's natural size, used only by a `"%max N"` scale. Parameters are colors, numbers or strings, each with a default. Inside the symbol they are referred to as `"$param.name"`, which may stand anywhere a value goes. A `use` item sets them with `params`. Symbols may use other symbols, up to 4 deep, and never themselves.

## Surfaces

```jsonc
"surfaces": {
  "window": { "layers": [ … ] },   // the whole window, under the content (skinDeco "window")
  "card":   { "layers": [ … ] },   // settings' skin card and other places that show the texture small; default: window's
  "map":    { "layers": [ … ], "minSize": [520, 320] }   // the map's ground, over land, under routes; not in a smaller map
}
```

A layer:

```jsonc
{ "id": "garland", "motion": "static" | "twinkle" | "frames",
  "scale": { "by": "width", "ref": 1000, "max": 1 },
  "when": { … }, "items": [ … ] }
```

- `static` layers are baked to a bitmap per size and appearance.
- `twinkle` layers repaint once per twinkle step.
- `frames` layers repaint at their own `fps` (at most 30), and only in the window in use. Elsewhere they hold where they last were.

The engine puts every layer under nothing that takes input, and hides it from accessibility.

## adorn

```jsonc
"adorn": {
  "room": 8,
  "tab-track":      [ { "kind": "drift", "depth": 5, "lumps": 22, "icicles": [1, 2], "fill": "$snow", "shade": "$shade" } ],
  "status-pill":    [ … ],
  "round-button":   [ … ],
  "primary-button": [ { "kind": "group", "clip": "self", "items": [ … ] }, { "kind": "use", "symbol": "bow", … } ]
}
```

Targets are fixed by the app. These are the places that call `snowCap` and `giftWrap` today:

| Target | Where | Radius |
|---|---|---|
| `tab-track` | the title bar's track of page tabs (`titleBar`) | `p.r(10)` |
| `status-pill` | the title bar's status pill | 999 (capsule) |
| `round-button` | every round button (`ui.go`'s button builder) | 999 |
| `primary-button` | the primary round button, drawn after `round-button`'s items | 999 |
| `tab-bar` | the Flutter app's own bottom tab bar; the Go app draws no `tab-bar` items. New: packs that use it set `minApp` to the release that ships it | 0 |

These targets are faces: where a pack has items for one, the app leaves out its own fill, border or mark, and the items are all there is. A skin whose character is in its controls, as Gundam's is, is made of these, not of a picture behind the text.

| Target | Where | `when.on` |
|---|---|---|
| `cell` | under the content of each cell of the board; `when.cell` is one of `hero`, `map`, `mode`, `takeover`, `groups`, `traffic`, `apps`, `events`. Over `map`'s ground there is no plate to draw: leave it to a light mark | the cell is open |
| `button` | a button's fill and border | the primary one |
| `picked` | a chosen tab, segment or mode (needs `look.pick: "bracket"`) | always |
| `exit` | the box round the exit's name (needs `look.pick: "bracket"`) | always |
| `pill` | the title bar's status pill | something needs attention |
| `switch-track`, `switch-knob` | a switch; the knob's box is a square as tall as the track, at the end it is on | it is on |

The words on them keep the palette's colors: `onAccent` on a primary button, `ink` elsewhere, so a face behind `ink` stays near `card`.

`adorn` keys use these names, for example `"tab-track": [ … ]`. Items there draw in the control's box. `$radius` is its corner radius, and `$w` and `$h` are its size. A new target is an app change, listed here with the `minApp` that has it.

## Motion

```json
"motion": { "twinkle": 900 }
```

`motion` is a top-level object, and `twinkle` is milliseconds per step. Everything that moves holds still when `when.motion` would be false, or when the area is narrower than 700 DIPs (previews and small cards). A `frames` layer then draws at time 0 and a `twinkle` layer at phase 0.

## Budgets (checked)

- `skin.json` at most 256 KB. The whole pack at most 2 MB, and each image at most 1 MB and 2048 px.
- At most 4,000 primitives drawn in a static layer and 600 in a twinkle layer, after `scatter` and `along` are expanded at a 1440×900 window.
- `particles`: `density` at least 1500, so at most about 860 particles at 1440×900.
- `frames` layers: at most 2 per surface.

## Tooling (for agents and people)

- `bowel skin check <dir>`: validates the schema, contrast and budgets, and that every `$` reference, symbol and image exists. Its output is one line per finding, `path.to.field: message`.
- `bowel skin render <dir> [--surface app|app-map|window|map|card|adorn] [--appearance light|dark] [--size 1280x800] [--scale 2] [--time 3.2] [--phase 5] [--lang zh|zh-Hant|en|ja] [--only <id>] -o out.png`: draws without the app running, with the real engine on a CPU painter. Its output is the image an agent looks at.
  - `app` is the app's main window wearing the pack, over the demo state the website's screenshots show: the Today board, in `--lang`. `app-map` is the same window with the map open, and its scene. The pack is registered for this one render, as if installed, in place of a built-in pack of the same id. No settings are read or written. Adornments show on their controls, and whatever moves is held at `--time` and `--phase`. **`app` and `app-map`, light and dark, at the default 1280×800 and 2×, are the gallery's covers.**
  - `window`, `map`, `card` and `adorn` draw one surface's layers alone, on its paper (`adorn` on sample controls), for authors. `--only` applies to these.
- `bowel skin key <dir>`: the key of a pack's previews, `<sha256>-e<EngineVersion>`. The sha256 covers each of the pack's files, path and contents, in path order. `skinpack.EngineVersion` goes up whenever the same pack would draw differently, so CI can skip rendering packs whose key it has already rendered.
- `bowel skin new <id> [--from paper]`: starts a pack.
- In the app, Settings → 皮肤 → 从文件夹载入: watches a folder and redraws on every save (development only).

`skins/AGENTS.md` walks an agent through that loop and lists common mistakes.

## The gallery

- **Source:** this repository's `skins/`. Contributions are pull requests. CI runs `check`, renders light and dark previews of each surface, and puts them in the PR.
- **Publishing:** on merge to `main`, CI builds `skins/index.json` (id, version, minApp, names, notes, tags, preview URLs, each file's sha256) and the packs as zips. It signs the index with the release key and publishes both to `bowel.dev/skins/`. The site's gallery page is built from the same index.
- **In the app:** Settings → 皮肤 lists the built-in packs and the installed ones, and opens a gallery that shows the index's previews. 下载 fetches the zip, checks its hash against the signed index, runs the same checks as `check`, and unpacks it into `<config>/skins/<id>/`. Installed packs can be updated (a newer `version`) and removed. A pack whose `minApp` is newer than the app is shown, but can't be installed.
- **The user's own:** `bowel skin use <dir>` (or an agent's `use_skin`) runs the same checks and copies the pack into `<config>/my-skins/<id>/`. It has no signature and needs none: the user put it there, and a pack is data. Its id may not be a built-in's or an installed pack's, a gallery download never replaces it, and the gallery offers it no updates. `<config>/my-skins/before.json` is the look `bowel skin back` returns to.
- **Submitting:** `bowel skin submit <id|dir>` (`internal/skinsubmit`) makes the pull request through the user's `gh` and GitHub's API, on a `skin/<id>` branch of their fork, touching only `skins/<id>/`. The user confirms each one, whatever the policy for agents. The gallery asks more than `check` does: an author, a license, names and notes in `zh` and `en`, a tag, and a `version` higher than the published one.
- **Built in:** `paper`, and a few others the app always has, so the first run and offline use work. The selected skin, if it is removed or fails to load, falls back to `paper`.
- **Mobile:** the same index and zips. The phone reads the same `skin.json`.

## Open questions (Flutter)

Found while writing the Flutter engine, which drew the phone before MyGo did; kept for what they ask of the spec. Where the spec was silent, the engine does what's written here, matching the Go engine where it had already decided. Each needs either a line in the spec or a change to a pack.

1. **A phone's window area.** The phone lays out `window` in the safe area: under the status bar, over the home indicator. Drawing isn't clipped to it, so light and particles still reach the screen's edges. Should the spec say so?
2. ~~**Christmas has no garland on the phone.**~~ Resolved on `skin-engine-go` (3bf6ad1): `garland-mobile` and `bulbs-mobile` are `platform: mobile`, with no width scale.
3. ~~**Layer `scale` on a phone.**~~ Resolved on `skin-engine-go` (c75ac66): `scale` takes `min`, and christmas `stars` and `snowfall` use `min: 0.7`. The phone already honored `min`.
4. **`tabBar`.** The phone reads it as "Flutter draws a tab bar along the bottom of the area". iOS's native bar doesn't count, so the bank still shows there. On Android, where Flutter draws the bar, the bank used to lie on top of it. The phone now has a `tab-bar` adorn target on that bar (table above), so a pack can put it back, for example a `ridge` with `edge: top` along it under `adorn["tab-bar"]`. Christmas doesn't have one yet; it is a pack change.
5. **The 700-DIP rule for motion.** Read literally, a phone (about 400 DIPs wide) never moves. The phone applies the rule only to `card` previews.
6. **`map.minSize`.** The phone's map is about 402×270, under `[520, 320]`. The phone ignores `minSize` and draws the map surface on every map that isn't expanded. `when.minWidth` on a layer already does the same job per layer. Should `minSize` go?
7. **Adorn and the control's content.** Adorn items draw over the control. A control that hands its fill to the engine (the phone's primary button) has its items drawn between its face and its label, so the ribbon sits under the text. Should the spec give the order?
8. **Adorn's seed.** The spec seeds a drift from the control's position, but a phone's controls move as a page scrolls. The phone seeds it from the control's words.
9. **Adorn targets on the phone:** `tab-track` covers the segmented control, the Android bar's open-tab pill and the TV's top tabs. `status-pill` is the map's status pill. `round-button` covers every filled or outlined button, chip and icon button. `primary-button` is the theme-colored button. `tab-bar` is Android's bottom tab bar.
10. **`ridge` with `depth`.** "depth(t) DIPs from the edge, less rough[0]·hash" is read as farther from the edge (y less), as the desktop drew it.
11. **Unspecified details, decided the same way in both engines:** `hash` is float32. `rand` uses `seed + i·7919 + slot·101`, with slots counted from 1, depth first in JSON order, over the copied item. A polygon point is retried with `+1000·attempt`, up to 32 tries. A linear gradient's `angle` is in CSS degrees. `text`'s `at` is the top left. A `{light, dark}` value has no other keys. A `width` of 0 is one device pixel. `grain`'s `amount` is DIP² per speck. `line`'s `to` is in the same space as `at`.
12. **In the Go ports but not in the spec yet:** `%min N`, `blink: [a, b]`, and `dots` `center`/`reach` (a fading, staggered screen). The phone draws them as the Go engine does.
13. **`particles`.** Its depth, start and phase hashes and the shapes' exact forms aren't specified, so the two engines' snow matches in kind, not flake for flake. `size` is a radius.
14. **Item `alpha`** multiplies into each color. It doesn't composite the group as a layer, so overlapping parts of one item show through each other.

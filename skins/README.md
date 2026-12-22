# Skins

Each folder here is a skin pack for Bowel: a `skin.json` and the images it names. They are published to the gallery at [bowel.dev/skins](https://bowel.dev/skins/), and the app downloads them from there (Settings → 皮肤 → 皮肤库 / Skin gallery). A pack is data only and never runs code; the app checks its signature and every file's hash before using it.

## Make one

You need an installed Bowel, not a copy of this repository.

With an agent: Settings → 皮肤 → 我的皮肤 → 复制提示词 (Copy prompt), say what you want, and send it to Claude Code, Codex or another agent. It reads [`AGENTS.md`](AGENTS.md) from the app (`bowel skin guide`), draws the skin for you to look at, and puts it on. To ask in a sentence from then on, add the skill, [`skills/bowel-skin`](../skills/bowel-skin/SKILL.md): `npx skills add 21stware/bowel --skill bowel-skin -g`.

By hand:

1. `bowel skin new my-skin --from paper`, then edit `my-skin/skin.json`. [`AGENTS.md`](AGENTS.md) has examples and the common mistakes; [`docs/skin-format.md`](../docs/skin-format.md) is the full format, and [`schema.json`](schema.json) describes every field.
2. Check and look: `bowel skin check my-skin`, then `bowel skin render my-skin --surface app --appearance dark -o dark.png`.
3. Put it on: `bowel skin use ./my-skin`. It is kept with your own skins; `bowel skin back` returns to the one before.
4. To share it, `bowel skin submit my-skin` opens a pull request with your GitHub CLI, after showing you what is published. CI checks the pack and posts light and dark previews. Once merged, the skin is in the gallery. A pull request made the ordinary way, from a fork, is as welcome.

Raise `version` whenever you change a published pack, so installed copies update.

## Here now

- [`paper`](paper/skin.json): the default, and the smallest real pack.
- [`christmas`](christmas/skin.json): the reference that uses nearly every feature.

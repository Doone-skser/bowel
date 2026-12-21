# Packs

Each folder here is a pack for Bowel's routing: a `pack.yaml` that adds a service (its sites, rule sets and apps) or a route group with several services. They are published to the pack gallery at `bowel.dev/packs/`, and the app lists them under Route groups → ＋ Import service pack (服务包库 / Gallery). The app checks the index's signature and the file's hash before it shows the confirmation, and nothing is added until the user confirms it there.

A pack is data. It never holds nodes, DNS servers, ports or scripts, and it can't change anything outside the routing it adds.

## Make one

1. Fork the repository and make `packs/<id>/pack.yaml`. The folder is named as the pack's `id`: `[a-z0-9-]`, 2–32 characters, and it never changes once published.
2. Start the file with the schema line, so that your editor checks it as you type:

   ```yaml
   # yaml-language-server: $schema=https://bowel.dev/packs/schema.json
   format: 1
   id: notion
   version: 1.0.0
   names: {zh: Notion, en: Notion}
   notes: {zh: Notion 的网页、桌面版和手机版, en: "Notion on the web, the desktop and phones"}
   tags: [work, docs]
   domains: [notion.so, notion.site, notion.com]
   apps:
     macos: [{name: Notion.app, id: notion.id}]
     windows: [Notion.exe]
     android: [notion.id]
   ```

   [`docs/pack-format.md`](../docs/pack-format.md) is the whole format; [`schema.json`](../internal/pack/schema.json) describes every field.
3. Check it: `bowel pack check --gallery packs/<id>/pack.yaml`, or for every pack, `go run ./internal/pack/cmd/packindex -check`.
4. Open a pull request. CI checks the pack and writes in its summary what it adds: sites, apps, and where its rule sets come from. Once merged, it is in the gallery.

Raise `version` whenever you change a published pack: installed copies update to a higher version only, and only the rules change; the group, the exit and what the user changed stay theirs. An app the new version adds waits until the user agrees to it.

## What the gallery takes

- Not what comes with Bowel: the AI, Streaming, Dev and Direct groups and their services are listed in the gallery from the app's own code (`internal/routes/services.go`), and their ids are taken.
- A service's own sites and apps. A list of everything in one country (`geo:cn`, `geoip:CN`) or a keyword shorter than 4 characters is refused: it takes traffic that isn't the service's.
- Apps only when they are the service's own. A browser or a general-purpose program carries every product's traffic, and the confirmation warns about it.
- Rule sets over https, from a source that is maintained. The confirmation lists their hosts.
- Words in every language you can write well; the others fall back to English, then Chinese.

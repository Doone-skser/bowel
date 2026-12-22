// Package skins holds what Go programs need of this folder of skin packs:
// the JSON Schema of skin.json (schema.json, written by
// scripts/skin-schema.py) and the guide to writing one (AGENTS.md), which
// the app hands to agents, so that they need no copy of the source. The packs themselves are data, one folder each.
package skins

import _ "embed"

// Schema is schema.json.
//
//go:embed schema.json
var Schema []byte

// Guide is AGENTS.md.
//
//go:embed AGENTS.md
var Guide string

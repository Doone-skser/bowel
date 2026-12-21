// Command packindex checks the packs in packs/ and builds the gallery that
// CI publishes under bowel.dev/packs/ (docs/pack-format.md §6).
//
//	go run ./internal/pack/cmd/packindex -check            # PRs: every pack as the gallery checks it
//	go run ./internal/pack/cmd/packindex -out build/packs  # main: index.json, .sig, files/, schema.json, contents.json, shipped.json
//
// The index is signed with MYGO_UPDATER_PRIVATE_KEY, the release key that
// signs app updates and the skin gallery; without it the build is refused
// unless -unsigned.
package main

import (
	"crypto/ed25519"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/skingallery"
)

func main() {
	packs := flag.String("packs", "packs", "the folder of packs, each packs/<id>/pack.yaml")
	out := flag.String("out", "", "where to write index.json, index.json.sig, files/, schema.json, contents.json and shipped.json")
	check := flag.Bool("check", false, "only check every pack as the gallery does, and say what each adds")
	unsigned := flag.Bool("unsigned", false, "build without signing (local tries, never published)")
	flag.Parse()

	b, err := pack.BuildIndex(*packs, time.Now())
	if err != nil {
		fail(err)
	}
	if *check {
		for _, e := range b.Index.Packs {
			hosts := ""
			if len(e.Hosts) > 0 {
				hosts = ", rule sets from " + strings.Join(e.Hosts, " ")
			}
			fmt.Printf("ok %s %s: %s pack, %s; %d services, %d sites, %d apps%s\n",
				e.ID, e.Version, e.Kind, e.Names.In("en"), e.Services, e.Sites, e.Apps, hosts)
		}
		return
	}
	if *out == "" {
		fail(fmt.Errorf("-out is required to build"))
	}
	var sig string
	if text := os.Getenv("MYGO_UPDATER_PRIVATE_KEY"); text != "" {
		k, err := skingallery.ParseKey(text)
		if err != nil || len(k) != ed25519.PrivateKeySize {
			fail(fmt.Errorf("MYGO_UPDATER_PRIVATE_KEY is not an Ed25519 private key in base64"))
		}
		sig = pack.Sign(ed25519.PrivateKey(k), b.JSON)
		// The app only trusts ReleaseKey: a build signed with any other key
		// would be published and then refused by every copy.
		pub, _ := skingallery.ParseKey(pack.ReleaseKey)
		if err := pack.Verify(pub, b.JSON, sig); err != nil {
			fail(fmt.Errorf("MYGO_UPDATER_PRIVATE_KEY is not the release key the app trusts (pack.ReleaseKey)"))
		}
	} else if !*unsigned {
		fail(fmt.Errorf("MYGO_UPDATER_PRIVATE_KEY is not set; pass -unsigned for a local build"))
	}
	list, err := contents(b)
	if err != nil {
		fail(err)
	}
	if err := b.Write(*out, sig); err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(*out, contentsFile), list, 0o644); err != nil {
		fail(err)
	}
	own, err := shipped()
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(*out, shippedFile), own, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("built %d packs into %s (signed: %v)\n", len(b.Index.Packs), *out, sig != "")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "packindex:", err)
	os.Exit(1)
}

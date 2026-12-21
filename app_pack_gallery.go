package main

// The pack gallery's side of the app (internal/pack's Catalog,
// docs/pack-format.md §6): the index it trusts, a pack fetched from it for
// the confirmation, and the updates of the packs installed from it, which
// follow the signed index instead of their link.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/pack"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/skingallery"
)

var (
	packCatalogOnce sync.Once
	packCatalogP    *pack.Catalog
	// packGalleryChecked is when the installed gallery packs were last
	// compared with the index.
	packGalleryChecked time.Time
	packGalleryMu      sync.Mutex
)

// packCatalog is the gallery as the app reads it, made the first time it
// is wanted. A development build may be pointed at another gallery and
// key, to try a local one: BOWEL_PACK_INDEX and BOWEL_PACK_KEY, as the
// skin gallery's BOWEL_SKIN_INDEX and BOWEL_SKIN_KEY. A build made with
// mygo build only trusts bowel.dev's, signed with the release key.
func (a *App) packCatalog() *pack.Catalog {
	packCatalogOnce.Do(func() {
		if packCatalogP != nil { // a test's
			return
		}
		c := &pack.Catalog{AppVersion: mygo.App.Version(), Client: a.http}
		if mygo.IsDev() {
			c.IndexURL = os.Getenv("BOWEL_PACK_INDEX")
			if k, err := skingallery.ParseKey(os.Getenv("BOWEL_PACK_KEY")); err == nil && len(k) == 32 {
				c.PublicKey = k
			}
		}
		packCatalogP = c
	})
	return packCatalogP
}

// galleryPacks is the gallery's index; fresh fetches it again.
func (a *App) galleryPacks(ctx context.Context, fresh bool) (*pack.Index, error) {
	return a.packCatalog().Index(ctx, fresh)
}

// fetchGalleryPack downloads gallery entry e and checks it against the
// signed index, for the confirmation. Nothing is saved.
func (a *App) fetchGalleryPack(ctx context.Context, e pack.Entry) (*pack.Fetched, error) {
	return a.packCatalog().Fetch(ctx, e)
}

// fetchGalleryLink fetches the gallery's pack that link, an address in the
// gallery's directory (pack.Catalog.In), is a file of: the version the
// signed index has now, whichever the link names. There is no other way to
// import such a link: without the index, or an entry in it, it fails.
func (a *App) fetchGalleryLink(ctx context.Context, link string) (*pack.Fetched, error) {
	idx, err := a.galleryPacks(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("%s%w", i18n.T("读不到服务包库：", "Couldn't read the gallery: "), err)
	}
	e, ok := a.packCatalog().At(idx, link)
	if !ok {
		return nil, errors.New(i18n.T("服务包库里没有这个地址的包", "The gallery has no pack at this address"))
	}
	if a.packCatalog().Installable(e) != nil {
		return nil, fmt.Errorf(i18n.T("需要 Bowel %s", "Needs Bowel %s"), e.MinApp)
	}
	return a.fetchGalleryPack(ctx, e)
}

// galleryInstalled is where gallery entry gid is, if it is installed
// (routes.Plan.PackOf), and the version installed. A pack imported from a
// plain link to the gallery's file counts: an update makes it the
// gallery's (upgradeGalleryPack).
func (a *App) galleryInstalled(gid string) (routes.ServiceConf, string, bool) {
	s := a.settings.Get()
	if id, m, ok := a.packs.FromGallery(gid); ok {
		if sv, ok := s.Routing.PackOf(id); ok {
			return sv, m.Version, true
		}
	}
	for id := range packIDs(s) {
		if p, m, ok := a.packs.Get(id); ok && m.Gallery == "" && a.packCatalog().IsFileOf(m.Source, gid) {
			sv, ok := s.Routing.PackOf(id)
			return sv, p.Version, ok
		}
	}
	return routes.ServiceConf{}, "", false
}

// followsGallery says whether an installed pack is updated from the index:
// one from the gallery, or from a plain link into it.
func (a *App) followsGallery(m pack.Meta) bool {
	if m.Gallery != "" {
		return true
	}
	_, in := a.packCatalog().In(m.Source)
	return in
}

// autoUpdateGalleryPacks compares the packs installed from the gallery
// with its index, once every pack.UpdateEvery, and puts in the newer
// versions. Only their rules change, as for a pack from a link. An index
// that can't be read, as when starting offline, is tried again after
// packGalleryRetry.
func (a *App) autoUpdateGalleryPacks() {
	packGalleryMu.Lock()
	due := time.Since(packGalleryChecked) >= pack.UpdateEvery
	if due {
		packGalleryChecked = time.Now()
	}
	packGalleryMu.Unlock()
	if !due {
		return
	}
	var ids []string
	for id := range packIDs(a.settings.Get()) {
		if _, m, ok := a.packs.Get(id); ok && m.Gallery != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	if err := a.updateGalleryPacks(context.Background(), ids, true); err != nil {
		log.Println("pack gallery:", err)
		packGalleryMu.Lock()
		packGalleryChecked = time.Now().Add(packGalleryRetry - pack.UpdateEvery)
		packGalleryMu.Unlock()
	}
}

// packGalleryRetry is how long after failing to read the index the app
// tries again by itself.
const packGalleryRetry = 15 * time.Minute

// updateGalleryPacks puts in the newer versions the gallery has of packs
// ids; fresh fetches the index again.
func (a *App) updateGalleryPacks(ctx context.Context, ids []string, fresh bool) error {
	idx, err := a.galleryPacks(ctx, fresh)
	if err != nil {
		return err
	}
	for _, id := range ids {
		done := a.begin("pack:" + id)
		err := a.upgradeGalleryPack(ctx, idx, id)
		done()
		if err != nil {
			a.packs.Failed(id, err)
			log.Printf("pack %s: %v", id, err)
		}
	}
	return nil
}

// upgradeGalleryPack puts in the gallery's version of installed pack id
// when it is newer than the one installed. A pack from a plain link to the
// gallery's file becomes the gallery's here, whatever its version: its file
// was never checked against the index. The caller marks the pack busy.
func (a *App) upgradeGalleryPack(ctx context.Context, idx *pack.Index, id string) error {
	was, ok := a.packs.Saved(id)
	m := was.Meta
	if !ok || !a.followsGallery(m) {
		return nil
	}
	adopt := m.Gallery == ""
	e, ok := idx.Find(m.Gallery)
	if adopt {
		e, ok = a.packCatalog().At(idx, m.Source)
	}
	if !ok || !adopt && !pack.Newer(e.Version, m.Version) || a.packCatalog().Installable(e) != nil {
		a.packs.Checked(id)
		return nil // gone from the gallery, or no newer one this app can use: keep it as it is
	}
	f, err := a.fetchGalleryPack(ctx, e)
	if err != nil {
		return err
	}
	if f.Pack == nil {
		return f.Findings.Err()
	}
	put := a.packs.Upgrade
	if adopt {
		put = a.packs.Adopt
	}
	changed, err := put(id, f)
	if err != nil {
		return err
	}
	return a.packFileChanged(ctx, id, changed, was)
}

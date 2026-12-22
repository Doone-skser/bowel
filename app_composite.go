package main

// Composite nodes (#152): a landing node reached through an entry, made by
// hand in Provider. The store keeps them (internal/provider/composite.go);
// the config gives each its entry group (core.Entry).

import (
	"context"
	"errors"
	"fmt"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/speed"
)

// addComposite makes a composite node of ch; link is its landing when ch
// takes none from a provider.
func (a *App) addComposite(ch provider.Chain, link string) (ProviderView, error) {
	done := a.begin("add")
	defer done()
	p, err := a.providers.AddComposite(ch, link)
	if err != nil {
		return ProviderView{}, err
	}
	return a.afterProviderAdded(p)
}

// editComposite changes what composite node id is made of; link as in
// addComposite, "" keeping a link it has. A config the core refuses puts
// the chain it had back.
func (a *App) editComposite(id string, ch provider.Chain, link string) error {
	done := a.begin("provider:" + id)
	defer done()
	before, ok := a.providers.Get(id)
	if !ok || before.Chain == nil {
		return fmt.Errorf(i18n.T("没有这个复合节点: %s", "No such composite node: %s"), id)
	}
	old, _ := a.providers.Content(id)
	if _, err := a.providers.SetChain(id, ch, link); err != nil {
		return err
	}
	if err := a.applyConfig(); err != nil {
		if before.Chain.LandingFrom != "" {
			_, _ = a.providers.SetChain(id, *before.Chain, "")
		} else {
			_, _ = a.providers.SetChain(id, *before.Chain, string(old))
		}
		_ = a.applyConfig()
		return fmt.Errorf(i18n.T("没有改：内核不接受改过的配置。%w", "Not changed: the core refuses the changed config. %w"), err)
	}
	go a.healthCheck(id)
	return nil
}

// entryTestKey is what is pending while testEntries runs.
const entryTestKey = "test-entries"

// testEntries tests, now, nodes a composite node may enter by: each on the
// default route's main target, as their providers' rows are, and their
// pings, which show as they come.
func (a *App) testEntries(ctx context.Context, nodes []string) error {
	if _, err := a.core.Client(); err != nil {
		return err
	}
	url := mainURLs(a.settings.Get())[routes.Default]
	done := a.begin(entryTestKey)
	defer done()
	ctx, cancel := context.WithTimeout(ctx, testWait)
	defer cancel()
	list := make([]speed.Target, len(nodes))
	for i, n := range nodes {
		list[i] = speed.Target{Node: n, URL: url}
	}
	go a.pinger.Now(ctx, nodes) // not waited for: many servers leave a ping unanswered
	a.tests.Now(ctx, list)
	a.readTests()
	if ctx.Err() != nil {
		return errors.New(i18n.T("还没有测完，其余的结果会陆续出来", "Not all tested yet; the rest of the results will follow"))
	}
	return nil
}

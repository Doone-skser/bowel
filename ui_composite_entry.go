package main

// The entry of a composite node (#699): the dialog's button that says what
// it is, and the picker it opens, which lists every provider's nodes that
// can be one, with what the app has measured of them, in the rows of a
// route group's node picker (ui_home.go, ui_phone_nodes.go).

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
	"github.com/oboo/moho/internal/routes"
)

const (
	entryPickW = 600 // the picker's content
	// entryAutos is how many providers' fastest show before the rest are
	// asked for, so that they leave the nodes in sight.
	entryAutos = 3
)

func untestedWord() string { return i18n.T("未测速", "Not tested") }
func noUDPWord() string    { return i18n.T("· 不支持 UDP", "· no UDP") }

func entryAutoWord() string {
	return i18n.T("自动选最快的节点（推荐）", "The fastest node, picked by itself (recommended)")
}

// chainEntryBtn is the dialog's entry: its provider and node, with the
// node's delay. It opens the picker.
func (u *UI) chainEntryBtn(p *pal) {
	f := &u.prov.chain
	type entry struct {
		word            string
		node            bool
		delay           int
		tested, refused bool
	}
	cur := func() entry {
		from, name := f.entryFrom.Get(), f.entry.Get()
		if name == "" {
			return entry{word: u.providerName(from) + " · " + entryAutoWord()}
		}
		for _, n := range u.snap.Get().Nodes {
			if n.Provider == from && display(n.Name) == name {
				n = n.On(routes.Default)
				return entry{u.providerName(from) + " · " + n.Display, true, n.Delay, n.Tested, n.Refused}
			}
		}
		return entry{word: u.providerName(from) + " · " + name}
	}
	b := ui.ButtonBase().Key("chain-entry").Label(func() string { return i18n.T("入口节点", "Entry node") + ", " + cur().word })
	col := ctlFrame(b, p, ctlPlain, ctlM)
	b.Style(s.Justify(s.SpaceBetween), s.Gap(space2), s.PaddingRight(ctlPadX(ctlM)-2)).OnClick(func() { f.picking.Set(true) })
	b.Children(func() {
		ctlWord(p, func() string { return cur().word }, col, 500).Style(s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		ui.DynamicOn(cur, func(e entry) {
			if e.node {
				entryDelay(p, NodeView{Delay: e.delay, Tested: e.tested, Refused: e.refused})
			}
		})
		chevronRight(p.mute)
	})
	u.chainEntryDialog(p)
}

// entryDelay is n's delay in words: not tested, how it failed, or in ms.
func entryDelay(p *pal, n NodeView) {
	switch {
	case !n.Tested:
		ui.Text(untestedWord()).Style(s.FontSize(textLabel), s.TextColor(p.mute), s.NoWrap(true), s.NoShrink(true))
	case n.Delay <= 0:
		failedDelay(p, n, textMeta).Style(s.NoShrink(true))
	default:
		ui.Text(fmtDelay(n)).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(delayColor(p, n.Delay, true)), s.NoWrap(true), s.NoShrink(true))
	}
}

// entryFilter is what narrows the picker's list, and its order.
type entryFilter struct {
	query, from, region, sortBy string
	allAutos                    bool // every provider's fastest, not entryAutos of them
}

// entryChosen is the entry the form has.
type entryChosen struct{ from, node string }

// entryRows are the picker's rows: each provider's fastest, the columns'
// names and the nodes, with the names of the nodes listed, which a test
// takes, and how many there are without the filters. udpOnly is whether
// the landing takes only entries that carry UDP.
func (u *UI) entryRows(snap Snapshot, q entryFilter, cur entryChosen, udpOnly, testing bool) (list pickList, total int) {
	ids, nodes := chainSegments(snap)
	query := strings.ToLower(strings.TrimSpace(q.query))
	main := snap.route(routes.Default).Main
	all := pickRow{picking: true, words: true, testing: testing, sortBy: q.sortBy, mainName: main.Name, url: main.URL}
	var autos, rows []pickRow
	for _, id := range ids {
		total += len(nodes[id])
		if q.from != "" && q.from != id {
			continue
		}
		name := provByID(snap.Providers, id).Name
		named := query == "" || strings.Contains(strings.ToLower(name), query)
		// What the fastest is picked among, and the best measured of them.
		auto := all
		auto.kind, auto.from, auto.picked = "auto", name, cur == entryChosen{from: id}
		auto.n = NodeView{Name: "\x02" + id, Provider: id}
		for _, n := range nodes[id] {
			n = n.On(routes.Default)
			if !udpOnly || n.UDP {
				auto.place++
				if n.Tested && (!auto.n.Tested || n.Delay > 0 && (auto.n.Delay <= 0 || n.Delay < auto.n.Delay)) {
					auto.n.Delay, auto.n.Tested, auto.n.Refused = n.Delay, true, n.Refused
				}
			}
			if !named && !strings.Contains(strings.ToLower(n.Display), query) {
				continue
			}
			if !inRegion(n, q.region) {
				continue
			}
			row := all
			row.kind, row.n, row.from = "node", n, name
			row.picked = cur == entryChosen{id, display(n.Name)}
			row.showPlace = n.Where.Place == nil || !strings.Contains(n.Display, placeName(n))
			row.more = protoShort(n.Type) + " · " + name
			if row.showPlace || n.Where.Source != "name" {
				row.more = "· " + row.more
			}
			rows = append(rows, row)
		}
		// A provider's fastest is of no region.
		if named && q.region == "" {
			autos = append(autos, auto)
		}
	}
	if len(autos) > entryAutos+1 && !q.allAutos {
		var few []pickRow
		for i, a := range autos {
			if i < entryAutos || a.picked {
				few = append(few, a)
			}
		}
		autos = append(few, pickRow{kind: "autos", place: len(autos) - len(few)})
	}
	sortNodes(rows, func(r pickRow) NodeView { return r.n }, q.sortBy)
	list.rows = autos
	if len(rows) == 0 {
		list.rows = append(list.rows, pickRow{kind: "empty"})
		return list, total
	}
	cols := all
	cols.kind = "cols"
	list.rows = append(append(list.rows, cols), rows...)
	for _, r := range rows {
		list.shown = append(list.shown, r.n.Name)
	}
	return list, total
}

// inRegion is whether n leaves from region: "" any, "?" one not known.
func inRegion(n NodeView, region string) bool {
	switch region {
	case "":
		return true
	case "?":
		return n.Where.Place == nil
	}
	return n.Where.Place != nil && n.Where.Place.Country == region
}

// entryRegions are the regions of the nodes that can be an entry, as a
// menu has them: all, each country, and unknown where a node is.
func entryRegions(snap Snapshot) (vals, words []string) {
	ids, nodes := chainSegments(snap)
	unknown := false
	for _, id := range ids {
		for _, n := range nodes[id] {
			if n.Where.Place == nil {
				unknown = true
			} else if cc := n.Where.Place.Country; !slices.Contains(vals, cc) {
				vals = append(vals, cc)
			}
		}
	}
	slices.Sort(vals)
	if unknown {
		vals = append(vals, "?")
	}
	vals = append([]string{""}, vals...)
	for _, v := range vals {
		switch v {
		case "":
			words = append(words, i18n.T("全部地区", "All regions"))
		case "?":
			words = append(words, i18n.T("位置未知", "Unknown location"))
		default:
			words = append(words, regionMenuLabel(v))
		}
	}
	return vals, words
}

// chainEntryDialog is the picker, over the composite node's dialog. A press
// on a row chooses it and goes back.
func (u *UI) chainEntryDialog(p *pal) {
	f := &u.prov.chain
	ui.Dialog(f.picking, func(panel ui.Element) {
		panel.Key("entry-pick")
		c := ui.Current()
		phone := ui.Untrack(onPhone)
		query, from, region, sortBy := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
		allAutos, hold := ui.NewSignal(false), ui.NewSignal(false)
		testing := func() bool { return u.pending(entryTestKey) }

		// Under the pointer the nodes keep their order as results come, as
		// the route group's do; another filter or order sorts them afresh.
		var held []pickRow
		var heldFor entryFilter
		type listed struct {
			pickList
			total int
		}
		made := ui.NewMemoFunc(func() listed {
			q := entryFilter{query.Get(), from.Get(), region.Get(), sortBy.Get(), allAutos.Get()}
			snap := u.snap.Get()
			_, nodes := chainSegments(snap)
			l, total := u.entryRows(snap, q, entryChosen{f.entryFrom.Get(), f.entry.Get()}, provider.AllUDP(chainLandingKind(f, nodes)), testing())
			if hold.Get() && q == heldFor && len(l.rows) == len(held) {
				l.rows = holdOrder(l.rows, held, pickKey)
			}
			held, heldFor = l.rows, q
			return listed{l, total}
		}, func(a, b listed) bool { return reflect.DeepEqual(a, b) })
		list := ui.NewMemoFunc(func() pickList { return made.Get().pickList }, func(a, b pickList) bool { return reflect.DeepEqual(a, b) })

		choose := func(from, node string) {
			f.entryFrom.Set(from)
			f.entry.Set(node)
			f.picking.Set(false)
		}
		ground := s.Palette.Background // a dialog's, which the columns' names hide the rows with
		if !phone {
			panel.Style(s.Padding(paneX)) // as deep as the rows' inset, which hangs into it
		}
		dialogBox(panel, p, entryPickW, func() {
			if !phone { // its padding and its border
				panel.Style(s.MaxWidth(entryPickW + 2*paneX + 2))
			}
			dialogTitle(p, i18n.T("选择入口节点", "Choose the entry node"))
			ui.Row().Key("filters").Style(s.Wrap(true), s.GapX(space2), s.GapY(space2), s.Align(s.Center)).Children(func() {
				box := ctlFieldBox(ui.Row().Key("search"), p, ctlM).Style(s.Grow(1), s.Basis(0), s.MinWidth(180))
				if phone {
					box.Style(s.Basis(s.Percent(100)))
				}
				box.Children(func() {
					searchGlyph(p.faint)
					in := ui.TextInputBase(query).Placeholder(i18n.T("搜索节点或提供商", "Search nodes or providers")).Key("entry-q").Label(i18n.T("搜索节点或提供商", "Search nodes or providers")).
						OnKey(func(e ui.KeyEvent) bool {
							if e.Key != ui.KeyEscape || query.Peek() == "" {
								return false
							}
							query.Set("")
							return true
						})
					ctlBareInput(in)
				})
				type opts struct{ ids, names, regions, places []string }
				ui.DynamicOn(func() string {
					ids, _ := chainSegments(u.snap.Get())
					var names []string
					for _, id := range ids {
						names = append(names, u.providerName(id))
					}
					vals, _ := entryRegions(u.snap.Get())
					return fmt.Sprint(ids, names, vals)
				}, func(string) {
					o := ui.Untrack(func() (o opts) {
						o.ids, _ = chainSegments(u.snap.Get())
						for _, id := range o.ids {
							o.names = append(o.names, u.providerName(id))
						}
						o.regions, o.places = entryRegions(u.snap.Get())
						return o
					})
					if len(o.ids) > 1 {
						selectMenu(p, from, append([]string{""}, o.ids...), append([]string{i18n.T("全部提供商", "All providers")}, o.names...)).
							Key("entry-from").Label(i18n.T("入口在哪个提供商", "The entry's provider")).Style(s.MaxWidth(150))
					}
					if len(o.regions) > 2 {
						selectMenu(p, region, o.regions, o.places).Key("entry-region").Label(i18n.T("地区", "Region")).Style(s.MaxWidth(130))
					}
				})
				busyButton(p, i18n.T("测速", "Test"), i18n.T("测速中…", "Testing…"), ctlPlain, ctlM, testing).Key("entry-test").
					Tooltip(i18n.T("测列表里每个节点的 Ping 和延迟", "Tests the ping and delay of every node listed")).OnClick(func() {
					if shown := list.Peek().shown; u.app != nil && len(shown) > 0 {
						u.do(func() error { return u.app.testEntries(bg(), shown) })
					}
				})
			})

			rows := func() []pickRow { return list.Get().rows }
			if phone {
				w := dialogW(entryPickW)
				rows = phonePickRowsIn(p, list, func() float32 { return w() + 2*nodeRowX })
			}
			l := ui.List(rows, pickKey, func(it pickRow, _ ui.ListRow) {
				switch it.kind {
				case "auto":
					entryAutoRow(p, it, phone, func() { choose(it.n.Provider, "") })
				case "autos":
					ui.Row().Key("autos").Style(s.Padding(6, nodeX(), 10, nodeX())).Children(func() {
						link(p, fmt.Sprintf(i18n.T("还有 %d 个提供商可以自动选", "%d more providers to pick the fastest of"), it.place), func() { allAutos.Set(true) })
					})
				case "cols":
					if phone {
						phonePickHeadOn(p, it, func(b ui.Element) {
							keys := phonePickSortKeys(false)
							words := make([]string, len(keys))
							for i, k := range keys {
								words[i] = phonePickSortWord(k)
							}
							b.Menu(func(m *ui.Menu) { radioItems(m, sortBy, keys, words) })
						}).Style(s.Background(ground))
						return
					}
					pickColsOn(p, it, ground, sortBy.Set)
				case "empty":
					ui.Text(i18n.T("没有符合条件的节点", "No nodes match")).Key("empty").Style(s.FontSize(textBody), s.TextColor(p.mute), s.Padding(30, nodeX()))
				default:
					n := it.n
					u.seeOn("providers", n.Name, it.url)
					u.seePingOn("providers", n.Name)
					row := pickRowBtn(p, n.Name, it.picked, false, phone).Label(n.Display).OnClick(func() { choose(n.Provider, display(n.Name)) })
					if phone {
						row.Style(s.Height(phoneNodeH(p)), s.Padding(0, nodeRowX))
					}
					row.Children(func() {
						if phone {
							phonePickCells(p, it)
						} else {
							pickCells(p, it)
						}
					})
				}
			}).Header(func(it pickRow) bool { return it.kind == "cols" })
			if phone {
				l.EstimatedRowHeight(phoneNodeH(p))
			} else {
				l.EstimatedRowHeight(48)
			}
			// It opens on the entry there is.
			if i := ui.Untrack(func() int {
				return slices.IndexFunc(rows(), func(r pickRow) bool { return r.kind == "node" && r.picked })
			}); i > 0 {
				c.Post(func() { l.ScrollTo(i, s.Center) })
			}
			// The rows' words stand under the title's: their inset hangs out.
			// Its height is the window's, less what the dialog has around it.
			around := float32(230)
			if phone {
				around = 300
			}
			l.Key("entry-nodes").Style(s.Margin(0, -nodeX()), s.Height(func() float32 {
				return max(160, min(460, c.Size().Get().Height-around))
			})).OnHover(hold.Set)

			dialogFoot(func() {
				ui.Text(func() string {
					m := made.Get()
					return fmt.Sprintf(i18n.T("%d / %d 个节点", "%d of %d nodes"), len(m.shown), m.total)
				}).Style(s.FontSize(textMeta), s.FontFeatures("tnum"), s.TextColor(p.mute), s.Grow(1))
				cancel := button(p, i18n.T("取消", "Cancel"), ctlPlain, ctlM).Key("entry-cancel").OnClick(func() { f.picking.Set(false) })
				if phone || remoteUI() { // not the search, which would bring the keyboard up over the nodes
					cancel.Focus()
				}
			})
		})
	})
}

// entryAutoRow is a provider's fastest as the entry: what it is picked
// among, and the best delay measured of them.
func entryAutoRow(p *pal, it pickRow, phone bool, choose func()) {
	n, w := it.n, float32(nodeColW)
	if phone {
		w = max(w, it.cols.num)
	}
	pickRowBtn(p, pickKey(it), it.picked, false, phone).Label(it.from + " · " + entryAutoWord()).OnClick(choose).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(entryAutoWord()).Style(s.FontSize(textBody), s.FontWeight(600), s.TextColor(p.ink), s.MaxLines(1), s.Ellipsis("…"))
			ui.Text(it.from+" · "+fmt.Sprintf(i18n.T("%d 个节点", "%d nodes"), it.place)).Style(s.FontSize(textLabel), s.TextColor(p.mute), s.MaxLines(1), s.Ellipsis("…"))
		})
		ui.Row().Style(s.Width(w), s.NoShrink(true), s.Justify(s.End)).Children(func() {
			entryDelay(p, n)
		}).Tooltip(i18n.T("这些节点里测到的最低延迟", "The lowest delay measured of these nodes"))
		ui.Row().Style(s.Width(nodeMarkW), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
			if it.picked {
				ui.Icon(checkIcon).Style(s.Width(13), s.Height(13), s.TextColor(p.ink))
			}
		})
	})
}

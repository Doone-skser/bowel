package main

// MCP: agents (Claude Code, Codex, Cursor, …) read bowel's state and, as
// the user's policy says (settings' mcpPolicy: ask, allow or deny), change
// it. The app serves the tools on a unix socket in its data folder, for
// this user only; `bowel mcp` (main.go) bridges an agent's stdio to it.
//
// Reading is always allowed. A change is shown to the user first, as the
// settings it would change, when the policy is ask; the dialog can let the
// rest of that connection through. Every change an agent asks for is kept
// in a short list the 设置 > MCP page shows.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/core"
	"github.com/oboo/moho/internal/devnet"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/mcp"
	"github.com/oboo/moho/internal/nowindow"
	"github.com/oboo/moho/internal/routes"
	"github.com/oboo/moho/internal/settings"
)

// mcpSocket is where the app serves MCP: in its data folder (on Windows,
// see app_socket.go), or, when that path is too long for a unix socket,
// in the temporary folder.
func mcpSocket(dataDir string) string { return mcpSocketIn(socketDir(dataDir)) }

// olderMCPSocket is where bowel 0.4.9 and before served it, "" when that
// is mcpSocket.
func olderMCPSocket(dataDir string) string {
	return olderSocket(mcpSocket(dataDir), mcpSocketIn(dataDir))
}

func mcpSocketIn(dir string) string {
	p := filepath.Join(dir, "mcp.sock")
	if len(p) < 100 {
		return p
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("bowel-%d-mcp.sock", os.Getuid()))
}

// mcpErr is why the server is not serving, "" while it is.
var mcpErr atomic.Pointer[string]

// serveMCP serves the tools until ctx is done.
func (a *App) serveMCP(ctx context.Context) {
	dropOlderSocket(olderMCPSocket(a.dataDir))
	l, err := mcp.Listen(mcpSocket(a.dataDir))
	if err != nil {
		log.Println("mcp:", err)
		e := err.Error()
		mcpErr.Store(&e)
		return
	}
	mcpErr.Store(new(string))
	a.mcpServer().Accept(ctx, l)
}

// mcpCommand is how an agent starts bowel's MCP server: this executable,
// with the argument "mcp". Screenshots replace it with the installed path.
var mcpCommand = func() string {
	exe, err := os.Executable()
	if err != nil {
		return "bowel"
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return exe
}

// runMCPBridge is `bowel mcp`: it carries the agent's stdio to the running
// app, opening the app first when it is not running. An app older than
// this command, which an update has not restarted yet, is reached where
// it serves.
func runMCPBridge() error {
	data, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return err
	}
	paths := []string{mcpSocket(data)}
	if p := olderMCPSocket(data); p != "" {
		paths = append(paths, p)
	}
	return mcp.Bridge(paths, os.Stdin, os.Stdout, startOwnApp)
}

// startOwnApp opens this executable's app in the background: the .app on
// macOS, or the executable itself (which opens its window with no command)
// on Windows and Linux. Outside a bundle (go run, mygo dev) on macOS there
// is nothing to open.
func startOwnApp() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	if runtime.GOOS == "darwin" {
		bundle := filepath.Dir(filepath.Dir(filepath.Dir(exe))) // X.app/Contents/MacOS/x
		if !strings.HasSuffix(bundle, ".app") {
			return errors.New("not inside an .app; start Bowel first")
		}
		return nowindow.Command("open", "-g", bundle).Run()
	}
	// Windows and Linux have no bundle: the app is this same executable run
	// with no command, which opens its window (main.go). Start it in the
	// background rather than wait, so it outlives this short-lived bridge.
	cmd := nowindow.Command(exe)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reap it; only its launch mattered here
	return nil
}

// ---- Approval ----

// agentChange is one change an agent asked for, as the MCP page lists it.
type agentChange struct {
	At     time.Time
	Client string
	What   words
	// Outcome: "applied", "denied", "failed".
	Outcome string
	Error   string
}

var agentLog struct {
	mu   sync.Mutex
	list []agentChange // newest first
}

func (a *App) noteAgentChange(ch agentChange) {
	agentLog.mu.Lock()
	agentLog.list = append([]agentChange{ch}, agentLog.list...)
	if len(agentLog.list) > 30 {
		agentLog.list = agentLog.list[:30]
	}
	agentLog.mu.Unlock()
	if u := a.uiRef(); u != nil {
		u.settingsRedraw()
	}
}

func agentChanges() []agentChange {
	agentLog.mu.Lock()
	defer agentLog.mu.Unlock()
	return slices.Clone(agentLog.list)
}

// words are a few words in both languages, put in the interface's at the
// time they are shown.
type words struct{ zh, en string }

func (w words) String() string { return i18n.T(w.zh, w.en) }

// askAgent asks the user whether client may make the change what (detail
// says more). remember lets the rest of the connection through. Tests
// replace it.
var askAgent = func(ctx context.Context, client, what, detail string) (ok, remember bool, err error) {
	askMu.Lock() // one dialog at a time
	defer askMu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	type answer struct {
		r   mygo.MessageResult
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		mygo.App.Focus() // from the menu bar, the dialog must come to the front
		r, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:          mygo.MessageQuestion,
			Message:       fmt.Sprintf(i18n.T("%s 想修改 Bowel：%s", "%s wants to change bowel: %s"), client, what),
			Detail:        detail,
			Buttons:       []string{i18n.T("允许", "Allow"), i18n.T("拒绝", "Deny")},
			DefaultButton: 0, CancelButton: 1,
			CheckboxLabel: i18n.T("这次连接里不再询问", "Don't ask again for this connection"),
		})
		ch <- answer{r, err}
	}()
	select {
	case ans := <-ch:
		if ans.err != nil {
			return false, false, ans.err
		}
		return ans.r.Button == 0, ans.r.Button == 0 && ans.r.CheckboxChecked, nil
	case <-ctx.Done(): // the agent gave up, or left
		return false, false, ctx.Err()
	}
}

var askMu sync.Mutex

var errDenied = errors.New("denied")

// approve lets a change through as the policy says, asking when it is ask.
func (a *App) approve(ctx context.Context, s *mcp.Session, what words, detail string) error {
	if isLocal(s) { // the user's own command (app_cli.go): nothing to ask
		return nil
	}
	switch a.settings.Get().Policy() {
	case "allow":
		return nil
	case "deny":
		a.noteAgentChange(agentChange{At: time.Now(), Client: s.Name(), What: what, Outcome: "denied"})
		return unattendedNote(s, errors.New(i18n.T("Bowel 设置为不允许 agent 做变更（设置 > MCP）。请让用户自己修改，或请用户改这项设置。",
			"Bowel is set not to let agents make changes (Settings > MCP). Ask the user to make the change, or to change that setting.")))
	}
	if s.Get("allowed") == true {
		return nil
	}
	ok, remember, err := askAgent(ctx, s.Name(), what.String(), detail)
	if err == nil && !ok {
		err = errDenied
	}
	if err != nil {
		a.noteAgentChange(agentChange{At: time.Now(), Client: s.Name(), What: what, Outcome: "denied"})
		if errors.Is(err, errDenied) {
			return errors.New(i18n.T("用户拒绝了这次变更。", "The user denied this change."))
		}
		return unattendedNote(s, err) // the daemon's, which can't ask
	}
	if remember {
		s.Set("allowed", true)
	}
	return nil
}

// relocateAfterChange measures where the nodes the settings now use exit.
//
// The nodes a route is pinned to are measured at once: the core's groups take
// a moment to show a change, and until they do locateExits would measure the
// nodes that were in use before it. The rest of the routes follow once the
// groups are there.
func (a *App) relocateAfterChange() {
	for _, r := range a.routes() {
		if !r.Direct && r.Policy.Fixed != "" {
			a.probe(r.Policy.Fixed)
		}
	}
	time.Sleep(1500 * time.Millisecond)
	a.locateExits(false)
}

// change is an approved action: it asks, runs do, and notes the outcome.
func (a *App) change(ctx context.Context, s *mcp.Session, what words, detail string, do func() error) error {
	ran, err := a.changeOnly(ctx, s, what, detail, do)
	if ran && err == nil {
		// The change may have moved a route onto a node whose place is only
		// what its name says. Picking a node by hand measures it; a change
		// made here, or a group that moved on its own, went without, and the
		// map kept the name's guess.
		go a.relocateAfterChange()
	}
	return err
}

// changeOnly is change without looking at the nodes again, for one that
// can't move a route (a skin). ran says whether do was run.
func (a *App) changeOnly(ctx context.Context, s *mcp.Session, what words, detail string, do func() error) (ran bool, err error) {
	if err := a.approve(ctx, s, what, detail); err != nil {
		return false, err
	}
	err = do()
	if isLocal(s) { // the list is of what agents asked for
		return true, err
	}
	ch := agentChange{At: time.Now(), Client: s.Name(), What: what, Outcome: "applied"}
	if err != nil {
		ch.Outcome, ch.Error = "failed", err.Error()
	}
	a.noteAgentChange(ch)
	return true, err
}

// changeSettings is a change of the saved settings by edit: it is checked,
// shown as what it changes, approved, then saved and applied. edit runs
// again on the settings as they are then. It returns what changed.
func (a *App) changeSettings(ctx context.Context, s *mcp.Session, what words, edit func(*settings.Settings) error) ([]string, error) {
	old := a.settings.Get()
	next := old.Clone()
	if err := edit(&next); err != nil {
		return nil, err
	}
	next.Tidy() // as updateSettings will: the diff the user approves is what is saved
	if err := next.Validate(); err != nil {
		return nil, err
	}
	diff := a.settingsDiff(old, next)
	if len(diff) == 0 {
		return nil, nil
	}
	err := a.change(ctx, s, what, strings.Join(diff, "\n"), func() error {
		var editErr error
		err := a.updateSettings(func(st *settings.Settings) { editErr = edit(st) })
		return errors.Join(editErr, err)
	})
	return diff, err
}

// secretKeys are the settings an agent reads only as set or not, a dot
// before each level inside a group of them.
var secretKeys = []string{"extSecret", "authentication", "tailnet.authKey"}

// hiddenSecret stands for a secret that is set.
const hiddenSecret = "••••"

// settingsMap is s as its JSON keys, with the secrets hidden: secretKeys,
// and what signs in inside a link.
func settingsMap(s settings.Settings) map[string]any {
	m := settingsJSON(s)
	for _, k := range secretKeys {
		hideSecret(m, k)
	}
	return hideLinks(m).(map[string]any)
}

// settingsJSON is s as its JSON keys, with nothing hidden. Every setting is
// there: one that settings.json leaves out while it is empty is as empty as
// its kind gets.
func settingsJSON(s settings.Settings) map[string]any {
	b, _ := json.Marshal(s)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	for _, f := range reflect.VisibleFields(reflect.TypeFor[settings.Settings]()) {
		k, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if _, ok := m[k]; ok || k == "" || k == "-" || !f.IsExported() {
			continue
		}
		m[k] = emptyJSON(f.Type)
	}
	if m["mcpPolicy"] == "" {
		m["mcpPolicy"] = "ask"
	}
	return m
}

// emptyJSON is the empty value of t as JSON reads it: a list or a map with
// nothing in it rather than null, which doesn't say what goes there.
func emptyJSON(t reflect.Type) any {
	switch t.Kind() {
	case reflect.Slice:
		return []any{}
	case reflect.Map:
		return map[string]any{}
	}
	var v any
	b, _ := json.Marshal(reflect.Zero(t).Interface())
	_ = json.Unmarshal(b, &v)
	return v
}

// linkLogin is the login a link has before its host, and linkKey the value
// of a parameter that is named as a key is. A key in the path looks like
// any other path and is not told apart.
var (
	linkLogin = regexp.MustCompile(`://[^/?#\s"]+@`)
	linkKey   = regexp.MustCompile(`(?i)([?&][^=&#\s"]*(?:token|key|secret|sig|passw|pwd|auth|credential)[^=&#\s"]*=)[^&#\s"]+`)
)

// hideInLinks is text with what signs in hidden in the links it has.
func hideInLinks(text string) string {
	return linkKey.ReplaceAllString(linkLogin.ReplaceAllString(text, "://"+hiddenSecret+"@"), "${1}"+hiddenSecret)
}

// linkSecrets are what hideInLinks hides in v, a JSON value.
func linkSecrets(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // & is where a parameter starts
	_ = enc.Encode(v)
	return strings.Join(append(linkLogin.FindAllString(b.String(), -1), linkKey.FindAllString(b.String(), -1)...), "\n")
}

// hideLinks is a copy of v, a JSON value, with hideInLinks done to its text.
func hideLinks(v any) any {
	switch v := v.(type) {
	case string:
		return hideInLinks(v)
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = hideLinks(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = hideLinks(e)
		}
		return out
	}
	return v
}

// shownSites is list with what signs in hidden in its links.
func shownSites(list []routes.Target) []routes.Target {
	list = slices.Clone(list)
	for i := range list {
		list[i].URL = hideInLinks(list[i].URL)
	}
	return list
}

// hideSecret hides the secret k, one of secretKeys, in m.
func hideSecret(m map[string]any, k string) {
	if group, rest, ok := strings.Cut(k, "."); ok {
		if in, ok := m[group].(map[string]any); ok {
			hideSecret(in, rest)
		}
		return
	}
	switch v := m[k].(type) {
	case string:
		if v != "" {
			m[k] = hiddenSecret
		}
	case []any:
		for i, e := range v {
			if str, ok := e.(string); ok {
				user, _, _ := strings.Cut(str, ":")
				v[i] = user + ":" + hiddenSecret
			}
		}
	}
}

// settingsDiff is what changes from old to next, a line each, for people.
func (a *App) settingsDiff(old, next settings.Settings) []string {
	om, nm := settingsMap(old), settingsMap(next)
	or, nr := settingsJSON(old), settingsJSON(next)
	changed := i18n.T("已修改", "changed")
	keys := make([]string, 0, len(nm))
	for k := range nm {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	// Secrets are masked in what is shown, so a change is one the mask
	// hides. Compare the real values and say that it changed, never the
	// value itself: the user approving the change must see it.
	for _, k := range secretKeys {
		if secretRaw(old, k) != secretRaw(next, k) {
			out = append(out, fmt.Sprintf("%s: %s", k, changed))
		}
	}
	for _, k := range keys {
		if slices.Contains(secretKeys, k) {
			continue
		}
		if reflect.DeepEqual(or[k], nr[k]) {
			continue
		}
		if k == "rules" {
			out = append(out, a.rulesDiff(old.Rules, next.Rules)...)
			continue
		}
		// Compared as they are and shown hidden, so that a link whose login
		// alone changed is said to go and come.
		ol, ok1 := or[k].([]any)
		nl, ok2 := nr[k].([]any)
		if ok1 || ok2 {
			before := len(out)
			for _, e := range nl {
				if !slices.ContainsFunc(ol, func(o any) bool { return reflect.DeepEqual(o, e) }) {
					out = append(out, fmt.Sprintf("%s: + %v", k, hideLinks(e)))
				}
			}
			for _, e := range ol {
				if !slices.ContainsFunc(nl, func(n any) bool { return reflect.DeepEqual(n, e) }) {
					out = append(out, fmt.Sprintf("%s: − %v", k, hideLinks(e)))
				}
			}
			if len(out) == before {
				out = append(out, k+": "+i18n.T("顺序调整", "reordered"))
			}
			continue
		}
		if !reflect.DeepEqual(om[k], nm[k]) {
			out = append(out, fmt.Sprintf("%s: %v → %v", k, show(om[k]), show(nm[k])))
		}
		if linkSecrets(or[k]) != linkSecrets(nr[k]) {
			out = append(out, fmt.Sprintf("%s: %s", k, i18n.T("链接里隐藏的部分已修改", "what is hidden in its link changed")))
		}
	}
	return out
}

// secretRaw is s's secret setting k as stored, for comparing two settings
// without showing either in a diff.
func secretRaw(s settings.Settings, k string) string {
	b, _ := json.Marshal(s)
	for _, part := range strings.Split(k, ".") {
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil {
			return ""
		}
		b = m[part]
	}
	return string(b)
}

// show is a setting's value in a diff: a string as it is, "" as "".
func show(v any) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (a *App) rulesDiff(old, next []routes.UserRule) []string {
	var out []string
	for _, r := range next {
		i := slices.IndexFunc(old, r.Same)
		switch {
		case i < 0:
			out = append(out, fmt.Sprintf("rules: + %s → %s", r.Core(), routes.Title(a.route(r.Route))))
		case old[i].Route != r.Route:
			out = append(out, fmt.Sprintf("rules: %s %s → %s", r.Core(), routes.Title(a.route(old[i].Route)), routes.Title(a.route(r.Route))))
		case old[i].Core() != r.Core():
			out = append(out, fmt.Sprintf("rules: %s → %s", old[i].Core(), r.Core()))
		}
	}
	for _, r := range old {
		if !slices.ContainsFunc(next, r.Same) {
			out = append(out, fmt.Sprintf("rules: − %s → %s", r.Core(), routes.Title(a.route(r.Route))))
		}
	}
	return out
}

// ---- Lookups ----

// findRoute is the route s names: its id, its Chinese name or its title.
func (a *App) findRoute(s string) (routes.Route, error) {
	s = strings.TrimSpace(s)
	for _, r := range a.routes() {
		if strings.EqualFold(s, r.ID) || s == r.Name || strings.EqualFold(s, routes.Title(r)) {
			return r, nil
		}
	}
	ids := make([]string, len(a.routes()))
	for i, r := range a.routes() {
		ids[i] = r.ID
	}
	return routes.Route{}, fmt.Errorf("%s: %q (%s)", i18n.T("没有这条路由", "No such route"), s, strings.Join(ids, ", "))
}

// findNode is the node s names: its name in the core, or its label when
// one node has it.
func (a *App) findNode(s string) (string, error) {
	nodes := a.snapshot().Nodes
	for _, n := range nodes {
		if n.Name == s {
			return n.Name, nil
		}
	}
	var hits []string
	for _, n := range nodes {
		if strings.EqualFold(n.Display, s) || strings.EqualFold(display(n.Name), s) {
			hits = append(hits, n.Name)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return "", fmt.Errorf(i18n.T("没有这个节点: %s", "No such node: %s"), s)
	}
	return "", fmt.Errorf(i18n.T("有多个节点叫 %s，请用节点的 name", "Several nodes are called %s; use the node's name"), s)
}

// ---- Views for agents ----

// mcpConn is a connection with its route and rule as the window's list
// words them: route alone is an id, which under an imported config's
// routing is g1, g2 and so on.
type mcpConn struct {
	Conn
	RouteName string `json:"routeName,omitempty"`
	RuleName  string `json:"ruleName,omitempty"`
	WhyName   string `json:"whyName,omitempty"`
}

type mcpRoute struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Direct  bool   `json:"direct"`
	// Reject: what this route gets is refused, not sent anywhere.
	Reject bool `json:"reject,omitempty"`
	// Auto: the route picks its fastest node by itself.
	Auto bool `json:"auto,omitempty"`
	// Node is the node it uses now (a node's name), "" for direct.
	Node      string `json:"node,omitempty"`
	NodeLabel string `json:"nodeLabel,omitempty"`
	UserRules int    `json:"userRules"`
	// Locked is the exit lock (lock_route); Refused, that its traffic is
	// refused now, takeover being off; Unheld, that the lock does not hold
	// now, nothing bringing the group's traffic to bowel.
	Locked  bool `json:"locked,omitempty"`
	Refused bool `json:"refused,omitempty"`
	Unheld  bool `json:"unheld,omitempty"`
	// Sites are its test sites, the main one first (what an automatic
	// route chooses its node by), as the node it uses did on each.
	Sites []mcpSite `json:"sites,omitempty"`
}

type mcpNode struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	Type     string `json:"type"`
	// DelayMs is the last test's; 0 failed. Absent when untested.
	DelayMs *int `json:"delayMs,omitempty"`
	// RefusedBySite: that test failed because the site answered and turned
	// the node away, not because nothing answered.
	RefusedBySite bool `json:"refusedBySite,omitempty"`
	// Error is why a failed test failed, once known: "dns", the server's
	// name did not resolve; "tcp", it resolved and the node still did not
	// answer. Absent when untested, when the test passed or the site
	// refused, while the cause is being looked up, and when it can't be:
	// the settings give the nodes' names DNS servers of their own.
	Error string `json:"error,omitempty"`
	Where string `json:"where,omitempty"`
}

// mcpSite is one of a route's test sites, as the node the route uses did
// on it.
type mcpSite struct {
	Name          string `json:"name"`
	URL           string `json:"url"`
	DelayMs       *int   `json:"delayMs,omitempty"`
	RefusedBySite bool   `json:"refusedBySite,omitempty"`
}

func (a *App) mcpRoutes(snap Snapshot) []mcpRoute {
	out := make([]mcpRoute, 0, len(snap.Routes))
	for _, r := range snap.Routes {
		v := mcpRoute{ID: r.ID, Name: r.Name, Summary: r.Summary, Direct: r.Direct, Reject: r.Reject, Auto: r.Auto, Node: r.Node, UserRules: r.Mine, Locked: r.Locked, Refused: r.Refused, Unheld: r.Unheld}
		if r.Node != "" {
			v.NodeLabel = a.display(r.Node)
			v.Sites = mcpSites(snap, r)
		}
		out = append(out, v)
	}
	return out
}

// mcpSites lists route r's test sites, its main one first, with what the
// node it uses did on each.
func mcpSites(snap Snapshot, r RouteView) []mcpSite {
	if r.Main.URL == "" {
		return nil
	}
	site := func(name, url string, ms int, tested, refused bool) mcpSite {
		s := mcpSite{Name: name, URL: hideInLinks(url)}
		if tested {
			s.DelayMs, s.RefusedBySite = &ms, refused
		}
		return s
	}
	main := site(r.Main.Name, r.Main.URL, 0, false, false)
	for _, n := range snap.Nodes {
		if n.Name == r.Node {
			n = n.On(r.ID)
			main = site(r.Main.Name, r.Main.URL, n.Delay, n.Tested, n.Refused)
			break
		}
	}
	out := []mcpSite{main}
	for _, s := range r.Sites {
		out = append(out, site(s.Name, s.URL, s.Delay, s.Tested, s.Refused))
	}
	return out
}

// mcpNodes lists the nodes, with their delays on a route's main target.
func mcpNodes(snap Snapshot, route string) []mcpNode {
	out := make([]mcpNode, 0, len(snap.Nodes))
	for _, n := range snap.Nodes {
		n = n.On(route)
		v := mcpNode{Name: n.Name, Label: n.Display, Provider: n.Provider, Type: n.Type}
		if n.Tested {
			d := n.Delay
			v.DelayMs, v.RefusedBySite, v.Error = &d, n.Refused, n.Error
		}
		if p := n.Where.Place; p != nil {
			v.Where = strings.TrimSpace(p.Country + " " + p.City + " (" + n.Where.Source + ")")
		}
		out = append(out, v)
	}
	return out
}

type mcpRule struct {
	Kind    string `json:"kind"`
	Value   string `json:"value"`
	Route   string `json:"route"`
	Mihomo  string `json:"mihomo"`
	Matches string `json:"matches"`
}

func mcpRules(rs []routes.UserRule) []mcpRule {
	out := make([]mcpRule, 0, len(rs))
	for _, r := range rs {
		out = append(out, mcpRule{Kind: r.Kind, Value: r.Value, Route: r.Route, Mihomo: r.Core(), Matches: r.Describe()})
	}
	return out
}

// editable are the keys update_settings takes: all but what has a tool of
// its own, and the policy, which only the user sets.
func editable(s settings.Settings) []string {
	var keys []string
	for k := range settingsMap(s) {
		if !slices.Contains(notEditable, k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

var notEditable = []string{"mcpPolicy", "rules", "mode", "systemProxy", "tun", "paused", "importedRouting"}

// parseTarget reads a host, URL, domain pattern or IP into a rule of kind
// ("" guesses) for route.
func parseTarget(kind, target, route string) (routes.UserRule, error) {
	return routes.ParseRule(kind, target, route)
}

// whitelists are the lists the whitelist tools edit.
var whitelists = []string{"direct", "bypass", "lan"}

func (a *App) whitelistView(s settings.Settings) map[string]any {
	var direct []mcpRule
	for _, r := range mcpRules(s.Rules) {
		if r.Route == "direct" {
			direct = append(direct, r)
		}
	}
	if direct == nil {
		direct = []mcpRule{}
	}
	return map[string]any{
		"direct": direct,
		"bypass": s.Bypass,
		"lan":    s.LanAllowedIPs,
		"about": map[string]string{
			"direct": "Your rules sending traffic to the direct route: it goes out without a proxy, through the core.",
			"bypass": "The system proxy's exceptions: apps that follow the system proxy don't send these to Bowel at all.",
			"lan":    "Addresses on the LAN allowed to use Bowel's proxy port when allowLan is on.",
		},
	}
}

// devNetView is get_dev_network's answer.
func (a *App) devNetView(s settings.Settings) map[string]any {
	env := a.devEnv()
	dev := overlayOf(s, env)
	outbounds := slices.Clone(dev.Outbounds)
	for i, o := range outbounds {
		if o.Tsnet != nil && o.Tsnet.AuthKey != "" {
			node := *o.Tsnet
			node.AuthKey = hiddenSecret
			outbounds[i].Tsnet = &node
		}
	}
	scenarios := []map[string]any{}
	for _, sc := range devnet.Scenarios() {
		scenarios = append(scenarios, map[string]any{"id": sc.ID, "name": sc.Name(), "on": !s.DevOff && !slices.Contains(s.DevOffScenarios, sc.ID)})
	}
	return map[string]any{
		"on": !s.DevOff, "scenarios": scenarios, "extra": s.DevExtra, "found": env, "warnings": a.devReport(s, false).Warnings,
		"bypass": dev.Bypass, "noProxy": dev.NoProxy, "rules": dev.Rules, "outbounds": outbounds, "tunExclude": dev.TunExclude, "dnsPolicy": dev.Policy,
	}
}

// ---- The server ----

func obj(props map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func str(desc string, enum ...string) map[string]any {
	m := map[string]any{"type": "string", "description": desc}
	if len(enum) > 0 {
		m["enum"] = enum
	}
	return m
}

func (a *App) mcpServer() *mcp.Server {
	routeIDs := make([]string, len(a.routes()))
	for i, r := range a.routes() {
		routeIDs[i] = r.ID
	}
	// No enum: groups made after the server started are routes too.
	routeArg := str("A route's id (" + strings.Join(routeIDs, ", ") + " when Bowel started; list_routes has them now), or its name.")
	srv := &mcp.Server{
		Name: "bowel", Title: "Bowel", Version: mygo.App.Version(),
		Instructions: mcpInstructions,
		Tools: []mcp.Tool{
			{
				Name: "get_status", Title: "Status", ReadOnly: true,
				Description: "Bowel's state now: the one light (ok, degraded, error, off) and its issue, the core, the mode, the takeover (system proxy, TUN, port, LAN), each route's node, and today's traffic.",
				Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
					snap, t := a.snapshot(), a.tick()
					return map[string]any{
						"state": snap.State, "issue": snap.Issue, "core": snap.Core, "mode": snap.Mode,
						"takeover": snap.Takeover, "routes": a.mcpRoutes(snap), "nodes": len(snap.Nodes),
						"providers": len(snap.Providers), "activeConnections": t.Active,
						"traffic":     map[string]int64{"downBps": t.Down, "upBps": t.Up, "todayDown": t.TodayDown, "todayUp": t.TodayUp, "monthDown": t.MonthDown},
						"agentPolicy": a.settings.Get().Policy(), "version": snap.Version,
						"ipv6": a.ipv6Report(), "headless": a.headless, "mcpHttp": mcpHTTPView(),
					}, nil
				},
			},
			{
				Name: "get_settings", Title: "Settings", ReadOnly: true,
				Description: "All settings by their keys in settings.json, the empty ones too (secrets hidden), the keys update_settings can change, and the choices of the keys that take one of a few values.",
				Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
					st := a.settings.Get()
					return map[string]any{"settings": settingsMap(st), "editable": editable(st), "choices": settingChoices()}, nil
				},
			},
			{
				Name: "list_routes", Title: "Routes and nodes", ReadOnly: true,
				Description: "The routes (kinds of traffic: default, ai, media, dev, direct) with the node each uses, and every node with its last delay and location. Every node can serve every proxied route. A route's sites are its test sites, the main one first, as the node it uses did on each: delayMs 0 is a failed test (a node's error then says why, once known: dns, its server's name did not resolve, which a provider's own DNS may fix; tcp, it resolved and the node did not answer), and refusedBySite says the site answered and turned that exit away rather than nothing answering (api.openai.com and api.anthropic.com do so for exits they don't serve), so another node may do where this one doesn't; an automatic route does not choose a node its main site refuses. When a provider's config is used under the user's own rules, `below` has that config's groups: what no rule of Bowel's matches goes by its rules, and default stands for where those send the rest. When a provider's own config routes the traffic alone, `imported` has its groups, the routes are those groups that rules point at, and only select groups can change. Its unusedSettings are the parts of that config that act on traffic and are not used (dns, hosts, tun, listeners, ports and the like): Bowel's own settings do those.",
				Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
					snap := a.snapshot()
					out := map[string]any{"routes": a.mcpRoutes(snap), "nodes": mcpNodes(snap, routes.Default)}
					if snap.Imported != nil {
						out["imported"] = mcpImported(snap.Imported)
					}
					if snap.Below != nil {
						out["below"] = mcpImported(snap.Below)
					}
					return out, nil
				},
			},
			{
				Name: "list_rules", Title: "Your rules", ReadOnly: true,
				Description: "The user's own rules: what each matches and its route. Also the imported rule sets, and the service packs installed (servicePacks). Every rule, the built-in ones too, applies in the order of the route group list (list_routes), from the top down: the first group with a rule that matches takes the connection, however specific a rule in a group below is. The developer networks come before every group, and a rule of the user's inside them before those.",
				Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
					return map[string]any{"rules": mcpRules(a.settings.Get().Rules), "ruleSets": a.mcpRuleSets(), "servicePacks": a.mcpPacks()}, nil
				},
			},
			{
				Name: "explain", Title: "Where would it go", ReadOnly: true,
				Description: "Where a connection to a host, URL or IP would go, and which rule decides. GeoSite and GeoIP lists are looked in. When no rule takes it, so the default route would, or the address a name resolves to may decide, sure is false.",
				Input:       obj(map[string]any{"target": str("A host, URL or IP, as api.openai.com; with a port after it where rules for ports should count (github.com:22, or :6881 for any host), and \"udp \" before it for UDP.")}, "target"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct {
						Target string `json:"target"`
					}
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					if a.importedNow() != nil {
						return map[string]any{"target": p.Target, "sure": false, "note": "An imported config's own rules are in use; Bowel can't evaluate them. Use list_connections to see which rule each connection matched."}, nil
					}
					conn, err := routes.ParseConn(p.Target)
					if err != nil {
						return nil, err
					}
					host := conn.Host
					// Direct and global modes decide before any rule does: direct
					// sends everything out without a proxy, global sends
					// everything by the default route's node. A locked group keeps
					// the core in rule mode, so the mode does not change anything
					// then. Developer networks still never reach a proxy.
					if st := a.settings.Get(); st.ImportedRouting == "" && !st.Routing.AnyLocked() && st.Mode != "rule" {
						if r, ok := overlayOf(st, a.devEnv()).Match(host); ok {
							return map[string]any{"host": host, "site": routes.Site(host), "sure": true, "userRule": false,
								"route": "direct", "rule": r.Text, "leavesBy": r.Target,
								"note": "A developer network: it never reaches a proxy. See get_dev_network."}, nil
						}
						if st.Mode == "direct" {
							return map[string]any{"host": host, "site": routes.Site(host), "sure": true, "userRule": false,
								"route": "direct", "rule": "mode direct",
								"note": "The proxy mode is direct: every connection goes out without a proxy."}, nil
						}
						return map[string]any{"host": host, "site": routes.Site(host), "sure": true, "userRule": false,
							"route": routes.Default, "rule": "mode global",
							"note": "The proxy mode is global: every connection uses the default route's node."}, nil
					}
					id, rule, _, mine, sure := routes.ExplainConn(conn, routes.Active(a.routes(), a.settings.Get().Rules), a.routes(), a.matchRuleSet)
					if st := a.settings.Get(); !mine {
						if r, ok := overlayOf(st, a.devEnv()).Match(host); ok {
							return map[string]any{"host": host, "site": routes.Site(host), "sure": true, "userRule": false,
								"route": "direct", "rule": r.Text, "leavesBy": r.Target,
								"note": "A developer network: it never reaches a proxy. See get_dev_network."}, nil
						}
					}
					out := map[string]any{"host": host, "site": routes.Site(host), "sure": sure, "userRule": mine}
					if sure {
						out["route"], out["rule"] = id, rule
					} else if id != "" {
						out["route"], out["rule"] = id, rule
						out["note"] = fmt.Sprintf("A rule of addresses before %s looks the name up (resolve): if the address it gets is in that rule, that rule takes it; else route %s.", rule, id)
					} else if a.belowNow() != nil {
						out["note"] = "No rule of the user's takes it, as far as can be told: the rules of the provider's config used under them decide, which Bowel can't evaluate. Use list_connections to see which rule each connection matched."
					} else {
						out["note"] = "No rule matches the host itself, so the default route usually takes it; a rule for an app, a port or the address the name resolves to can still decide."
					}
					return out, nil
				},
			},
			{
				Name: "get_dev_network", Title: "Developer networks", ReadOnly: true,
				Description: "What stays off the proxy and why: Tailscale's state, VPNs and split DNS found on this Mac, each scenario's switch, and what is added to the bypass list, rules and TUN.",
				Input:       obj(map[string]any{}),
				Run: func(ctx context.Context, _ *mcp.Session, raw json.RawMessage) (any, error) {
					return a.devNetView(a.settings.Get()), nil
				},
			},
			{
				Name: "list_connections", Title: "Connections", ReadOnly: true,
				Description: "Recent connections, newest first: app, host, route (its id and routeName), node, rule (ruleName as the window words it), traffic, and for a blocked one why it was refused: rule (a blocking rule), quic (its group blocks QUIC), udp (its group is locked and the node carries no UDP), off (locked, takeover is off), node (its group has no usable node), stun or device. Filter by a part of the host or app.",
				Input: obj(map[string]any{
					"filter": str("Only connections whose host or app contains this."),
					"status": str("Only these: active, closed, failed or blocked (refused by a rule).", "active", "closed", "failed", "blocked"),
					"limit":  map[string]any{"type": "integer", "description": "At most this many (default 50, at most 500).", "minimum": 1, "maximum": 500},
				}),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct {
						Filter, Status string
						Limit          int
					}
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					if p.Limit <= 0 || p.Limit > 500 {
						p.Limit = 50
					}
					all := a.connections()
					sort.SliceStable(all, func(i, j int) bool { return all[i].Start.After(all[j].Start) })
					f := strings.ToLower(p.Filter)
					services := a.settings.Get().Routing.Services
					out := []mcpConn{}
					for _, c := range all {
						if p.Status != "" && c.Status != p.Status {
							continue
						}
						if f != "" && !strings.Contains(strings.ToLower(c.Host), f) && !strings.Contains(strings.ToLower(c.App), f) && !strings.Contains(c.IP, f) {
							continue
						}
						mc := mcpConn{Conn: c, RuleName: ruleWord(c, services), WhyName: whyWord(c.Why)}
						if c.Route != "" {
							mc.RouteName = routes.Title(a.route(c.Route))
						}
						out = append(out, mc)
						if len(out) == p.Limit {
							break
						}
					}
					return map[string]any{"connections": out, "total": len(all)}, nil
				},
			},
			{
				Name: "list_providers", Title: "Providers", ReadOnly: true,
				Description: "The providers that supply nodes (subscriptions, links, files): their nodes, data used and expiry. Subscription URLs are masked.",
				Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
					return map[string]any{"providers": a.snapshot().Providers}, nil
				},
			},
			{
				Name: "get_logs", Title: "Core logs", ReadOnly: true,
				Description: "The core's recent log lines, newest last.",
				Input: obj(map[string]any{
					"level": str("Only this level and worse.", "debug", "info", "warning", "error"),
					"limit": map[string]any{"type": "integer", "description": "At most this many (default 100, at most 1000).", "minimum": 1, "maximum": 1000},
				}),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct {
						Level string
						Limit int
					}
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					if p.Limit <= 0 || p.Limit > 1000 {
						p.Limit = 100
					}
					rank := map[string]int{"debug": 0, "info": 1, "warning": 2, "error": 3}
					var out []LogLine
					for _, l := range a.logs(0) {
						if p.Level == "" || rank[l.Level] >= rank[p.Level] {
							out = append(out, l)
						}
					}
					if len(out) > p.Limit {
						out = out[len(out)-p.Limit:]
					}
					if out == nil {
						out = []LogLine{}
					}
					return map[string]any{"logs": out}, nil
				},
			},
			{
				Name: "get_whitelists", Title: "Whitelists", ReadOnly: true,
				Description: "The three whitelists: direct (sites sent straight out, without a proxy), bypass (the system proxy's exceptions) and lan (LAN addresses allowed to use the proxy).",
				Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
					return a.whitelistView(a.settings.Get()), nil
				},
			},
			{
				Name: "test_route", Title: "Test a route's nodes",
				Description: "Measures the delay of a route's nodes on its main test site now, and returns them. delayMs 0 is a failed test, and error says why when it can: dns, the node's server name did not resolve; tcp, it resolved and the node did not answer. refusedBySite says the site answered and turned the node away, as api.openai.com and api.anthropic.com do for exits they don't serve. Changes nothing.",
				Input:       obj(map[string]any{"route": routeArg}, "route"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct{ Route string }
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					r, err := a.findRoute(p.Route)
					if err != nil {
						return nil, err
					}
					if r.Direct {
						return nil, errors.New("this route uses no node")
					}
					err = a.testRoute(ctx, r.ID)
					snap := a.testedSnapshot(ctx, r.ID)
					out := map[string]any{"nodes": mcpNodes(snap, r.ID)}
					if err != nil {
						out["error"] = err.Error()
					}
					return out, nil
				},
			},

			// ---- Changes: as the policy says ----
			{
				Name: "set_mode", Title: "Set the mode",
				Description: "Changes the proxy mode: rule (routes by rules), global (everything through the default route's node) or direct (no proxy). Open connections are closed so they reconnect the new way.",
				Input:       obj(map[string]any{"mode": str("The mode.", "rule", "global", "direct")}, "mode"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct{ Mode string }
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					old := a.settings.Get().Mode
					if p.Mode == old {
						return "The mode is " + old + " already.", nil
					}
					err := a.change(ctx, s, words{"切换代理模式", "Switch the proxy mode"}, "mode: "+old+" → "+p.Mode, func() error { return a.setMode(p.Mode) })
					if err != nil {
						return nil, err
					}
					return "The mode is now " + p.Mode + ".", nil
				},
			},
			{
				Name: "set_takeover", Title: "Set the takeover", Destructive: true,
				Description: "Turns Bowel's takeover of this Mac's traffic on or off, and chooses its entries: the system proxy and TUN (all traffic; the first time macOS asks the user for an administrator's password). Give only what should change. Asking for TUN on while its status is error tries its core again.",
				Input: obj(map[string]any{
					"enabled":     map[string]any{"type": "boolean", "description": "Take over traffic at all (false pauses it, keeping the entries)."},
					"systemProxy": map[string]any{"type": "boolean", "description": "Use the system proxy."},
					"tun":         map[string]any{"type": "boolean", "description": "Use TUN."},
				}),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct {
						Enabled, SystemProxy, Tun *bool
					}
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					st := a.settings.Get()
					systemProxy, tun := st.SystemProxy, st.Tun
					// Pause keeps the saved entries, but asking to turn one on
					// must reach the setter that resumes it. An explicit off
					// still clears the saved entry for the next full resume.
					if st.Paused {
						if p.SystemProxy != nil && *p.SystemProxy {
							systemProxy = false
						}
						if p.Tun != nil && *p.Tun {
							tun = false
						}
					}
					var lines []string
					note := func(k string, from, to bool) {
						if from != to {
							lines = append(lines, fmt.Sprintf("%s: %v → %v", k, from, to))
						}
					}
					if p.SystemProxy != nil {
						note("systemProxy", systemProxy, *p.SystemProxy)
					}
					// TUN wanted and not had (its core did not start), or on
					// without the rule that points the system's DNS at it:
					// asking for it again is asking to try again.
					retry := p.Tun != nil && *p.Tun && st.Tun && a.tunFailed()
					if p.Tun != nil {
						note("tun", tun, *p.Tun)
					}
					if retry {
						lines = append(lines, "tun: retry")
					}
					if p.Enabled != nil {
						note("enabled", a.takeoverOn(st), *p.Enabled)
					}
					if len(lines) == 0 {
						return "Nothing to change.", nil
					}
					err := a.change(ctx, s, words{"更改接管", "Change the takeover"}, strings.Join(lines, "\n"), func() error {
						if p.SystemProxy != nil && *p.SystemProxy != systemProxy {
							if err := a.setSystemProxy(*p.SystemProxy); err != nil {
								return err
							}
						}
						if p.Tun != nil && (*p.Tun != tun || retry) {
							if err := a.setTun(*p.Tun); err != nil {
								return err
							}
						}
						if p.Enabled != nil && *p.Enabled != a.takeoverOn(a.settings.Get()) {
							return a.setTakeover(*p.Enabled)
						}
						return nil
					})
					if err != nil {
						return nil, err
					}
					return map[string]any{"changed": lines, "takeover": a.snapshot().Takeover}, nil
				},
			},
			{
				Name: "retake_system_proxy", Title: "Take the system proxy over again", Destructive: true,
				Description: "Points the system proxy back at Bowel when takeover wants it and it points elsewhere (status hijacked or error). set_takeover does nothing here, as the setting has not changed. What the system had before Bowel stays saved, to be put back when Bowel quits.",
				Input:       obj(map[string]any{}),
				Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
					st := a.settings.Get()
					if !a.takeoverOn(st) || !st.SystemProxy {
						return nil, errors.New("Bowel is not set to use the system proxy: turn it on with set_takeover")
					}
					cur, err := osProxy.check(st.MixedPort)
					if err != nil {
						return nil, err
					}
					if cur.Ours {
						return "Nothing to change: the system proxy points at Bowel.", nil
					}
					detail := fmt.Sprintf("system proxy → 127.0.0.1:%d", st.MixedPort)
					if err := a.change(ctx, s, words{"重新接管系统代理", "Take the system proxy over again"}, detail, a.retake); err != nil {
						return nil, err
					}
					return map[string]any{"takeover": a.snapshot().Takeover}, nil
				},
			},
			{
				Name: "select_node", Title: "Choose a route's node",
				Description: "Makes a proxied route use a node, or pick the fastest by itself (node \"auto\"). Nodes are named as list_routes gives them. Under an imported config, alone or below the user's rules, route is also any of its select groups by name and node one of its members; default then takes the members of the config's own group for the rest.",
				Input:       obj(map[string]any{"route": routeArg, "node": str("A node's name or label, or \"auto\".")}, "route", "node"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct{ Route, Node string }
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					if a.importedNow() != nil {
						return a.mcpSelectMember(ctx, s, p.Route, p.Node)
					}
					r, err := a.findRoute(p.Route)
					if im := a.belowNow(); im != nil {
						if err == nil && r.Below != "" { // the config's group for the rest
							return a.mcpSelectMember(ctx, s, im.Match(), p.Node)
						}
						if _, ok := im.GroupOf(p.Route); ok && err != nil {
							return a.mcpSelectMember(ctx, s, p.Route, p.Node)
						}
					}
					if err != nil {
						return nil, err
					}
					if r.Direct {
						return nil, errors.New("this route uses no node")
					}
					node, label := "", i18n.T("自动", "Auto")
					if !strings.EqualFold(p.Node, "auto") && p.Node != "" {
						if node, err = a.findNode(p.Node); err != nil {
							return nil, err
						}
						label = a.display(node)
					}
					cur := i18n.T("自动", "Auto")
					for _, rv := range a.snapshot().Routes {
						if rv.ID == r.ID && !rv.Auto && rv.Node != "" {
							cur = a.display(rv.Node)
						}
					}
					err = a.change(ctx, s, words{"为路由选择节点", "Choose a route's node"},
						fmt.Sprintf("%s: %s → %s", routes.Title(r), cur, label), func() error { return a.selectNode(r.ID, node) })
					if err != nil {
						return nil, err
					}
					return fmt.Sprintf("%s now uses %s.", r.ID, label), nil
				},
			},
			{
				Name: "lock_route", Title: "Lock or unlock a route's exit",
				Description: "The exit lock of a route group: locked, its traffic only goes through a node, and is refused rather than sent direct when no node can carry it, in global and direct mode it keeps its own rules and node, and while takeover is off the system proxy stays on Bowel so that its traffic is refused. Not for the default route, direct or reject, nor under an imported config.",
				Input:       obj(map[string]any{"route": routeArg, "locked": map[string]any{"type": "boolean"}}, "route", "locked"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct {
						Route  string
						Locked bool
					}
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					if a.importedNow() != nil {
						return nil, errors.New(i18n.T("导入的配置里没有 Bowel 的路由组，不能锁定出口", "An imported config has none of Bowel's route groups, so no exit can be locked"))
					}
					r, err := a.findRoute(p.Route)
					if err != nil {
						return nil, err
					}
					if !routes.Lockable(r.ID) {
						return nil, fmt.Errorf(i18n.T("路由组 %s 不能锁定出口", "Route group %s can't have its exit locked"), r.ID)
					}
					word, verb := words{"锁定出口", "Lock the exit"}, i18n.T("锁定", "locked")
					if !p.Locked {
						word, verb = words{"解除出口锁定", "Unlock the exit"}, i18n.T("解锁", "unlocked")
					}
					err = a.change(ctx, s, word, routes.Title(r), func() error { return a.setLocked(r.ID, p.Locked) })
					if err != nil {
						return nil, err
					}
					return fmt.Sprintf("%s %s.", r.ID, verb), nil
				},
			},
			{
				Name: "add_rule", Title: "Add a rule",
				Description: "Sends traffic to a route with a rule of the user's, which wins over the built-in ones. It replaces a rule for the same traffic. Open connections it now sends elsewhere are closed, so the change shows at once. kind: suffix (the domain and its subdomains; the default for names), domain (that name only), keyword (names containing it), ip (an address or CIDR; the default for addresses), geo (the domains of a GeoSite list in the core's data, e.g. youtube or google@cn), geoip (the addresses of a GeoIP list, e.g. CN or private), app (everything a program on this computer connects to, by its process name as list_connections shows it, e.g. Telegram.exe, or on macOS the bundle, e.g. Telegram.app; a path is taken too; never guessed, comes before every other rule; not for devices using this computer as a gateway, and not on Android or iOS). A target written geosite:youtube or geoip:cn, or as mihomo writes a rule (GEOSITE,youtube,Proxy, whose target is dropped), gives its own kind. A GeoSite or GeoIP list the data doesn't hold is refused.",
				Input: obj(map[string]any{
					"target":  str("A domain, *.domain, URL, keyword, IP/CIDR, GeoSite or GeoIP list, or a rule as mihomo writes it; with kind app, a program's name or path."),
					"route":   routeArg,
					"kind":    str("The kind of rule; when left out, guessed between the domain and IP kinds, or a GeoSite list for a word that names one.", routes.AllKinds()...),
					"resolve": map[string]any{"type": "boolean", "description": "For ip and geoip only: look a domain up to match a connection that comes with a name and no address (fake-ip, the proxy ports), at the cost of a DNS lookup for every name the rules before it miss. Without it such a connection goes on to the next rule (no-resolve). A mihomo rule given without no-resolve resolves too."},
				}, "target", "route"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct {
						Target, Route, Kind string
						Resolve             bool
					}
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					if err := a.rulesEditable(); err != nil {
						return nil, err
					}
					rt, err := a.findRoute(p.Route)
					if err != nil {
						return nil, err
					}
					r, err := parseTarget(p.Kind, p.Target, rt.ID)
					if err != nil {
						return nil, err
					}
					if p.Resolve && !routes.Resolvable(r.Kind) {
						return nil, fmt.Errorf("resolve is for ip and geoip rules, not %s", r.Kind)
					}
					r.Resolve = r.Resolve || p.Resolve
					if err := appRuleWorks(r); err != nil {
						return nil, err
					}
					diff, err := a.changeSettings(ctx, s, words{"添加规则", "Add a rule"}, func(st *settings.Settings) error {
						st.Rules = routes.Upsert(st.Rules, r)
						return nil
					})
					if err != nil {
						return nil, err
					}
					if diff == nil {
						return "That rule is there already.", nil
					}
					return map[string]any{"rule": mcpRules([]routes.UserRule{r})[0], "closedConnections": a.reroute(r, r.Route)}, nil
				},
			},
			{
				Name: "remove_rule", Title: "Remove a rule", Destructive: true,
				Description: "Takes out the user's rule for some traffic, as list_rules shows it (kind and value, or the target as add_rule took it).",
				Input: obj(map[string]any{
					"target": str("The rule's value, or what was given to add_rule."),
					"kind":   str("The rule's kind; guessed when left out.", routes.AllKinds()...),
				}, "target"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct{ Target, Kind string }
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					if err := a.rulesEditable(); err != nil {
						return nil, err
					}
					r, err := a.ruleFor(p.Kind, p.Target)
					if err != nil {
						return nil, err
					}
					_, err = a.changeSettings(ctx, s, words{"删除规则", "Remove a rule"}, func(st *settings.Settings) error {
						st.Rules = routes.Remove(st.Rules, r)
						return nil
					})
					if err != nil {
						return nil, err
					}
					return map[string]any{"removed": mcpRules([]routes.UserRule{r})[0], "closedConnections": a.reroute(r, "")}, nil
				},
			},
			{
				Name: "whitelist_add", Title: "Add to a whitelist",
				Description: "Adds entries to a whitelist. direct: sites (domain, *.domain, URL or IP/CIDR) that go out without a proxy, as rules to the direct route. bypass: the system proxy's exceptions (as *.example.com, 192.168.0.0/16). lan: LAN addresses or CIDRs allowed to use the proxy port.",
				Input: obj(map[string]any{
					"list":    str("Which whitelist.", whitelists...),
					"entries": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "description": "What to add."},
				}, "list", "entries"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					return a.whitelistEdit(ctx, s, raw, true)
				},
			},
			{
				Name: "whitelist_remove", Title: "Remove from a whitelist", Destructive: true,
				Description: "Takes entries out of a whitelist (direct, bypass or lan), as get_whitelists shows them.",
				Input: obj(map[string]any{
					"list":    str("Which whitelist.", whitelists...),
					"entries": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "description": "What to remove."},
				}, "list", "entries"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					return a.whitelistEdit(ctx, s, raw, false)
				},
			},
			{
				Name: "update_settings", Title: "Change settings", Destructive: true,
				Description: "Changes saved settings, by their keys as get_settings gives them (as {\"logLevel\": \"debug\", \"ipv6\": false}). A list replaces the whole list. The change is checked, then the core reloads; when the core refuses it, nothing is kept. Not here: mode (set_mode), takeover (set_takeover), rules (add_rule, remove_rule) and the agent policy (only the user sets it).",
				Input: obj(map[string]any{
					"changes": map[string]any{"type": "object", "description": "Keys and their new values.", "minProperties": 1},
				}, "changes"),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct {
						Changes map[string]json.RawMessage `json:"changes"`
						// Confirmed: the person at the terminal typed the
						// confirmation that loosening the policy asks for
						// (internal/cli's confirmPolicy). Only bowel's own
						// command line sends it, and not in the schema: from
						// an agent, which can't change the policy, it means
						// nothing.
						Confirmed bool `json:"confirmed"`
					}
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					patch, err := a.settingsPatch(p.Changes, isLocal(s), p.Confirmed)
					if err != nil {
						return nil, err
					}
					diff, err := a.changeSettings(ctx, s, words{"修改设置", "Change settings"}, func(st *settings.Settings) error {
						return json.Unmarshal(patch, st)
					})
					if err != nil {
						return nil, err
					}
					if diff == nil {
						return "Nothing to change: the settings have these values already.", nil
					}
					return map[string]any{"changed": diff}, nil
				},
			},
			{
				Name: "update_providers", Title: "Update providers",
				Description: "Downloads subscriptions again: one provider by id, or every enabled subscription.",
				Input:       obj(map[string]any{"id": str("A provider's id from list_providers; all when left out.")}),
				Run: func(ctx context.Context, s *mcp.Session, raw json.RawMessage) (any, error) {
					var p struct{ ID string }
					if err := mcp.Args(raw, &p); err != nil {
						return nil, err
					}
					what := "all"
					if p.ID != "" {
						pv, ok := a.providers.Get(p.ID)
						if !ok {
							return nil, fmt.Errorf("no provider %q", p.ID)
						}
						what = pv.Name
					}
					err := a.change(ctx, s, words{"更新 Provider", "Update Providers"}, what, func() error {
						if p.ID != "" {
							return a.updateProvider(ctx, p.ID)
						}
						return a.updateAll(ctx)
					})
					if err != nil {
						return nil, err
					}
					return map[string]any{"providers": a.snapshot().Providers}, nil
				},
			},
			{
				Name: "flush_dns", Title: "Flush DNS",
				Description: "Clears the core's DNS cache and its fake-ip mappings.",
				Run: func(ctx context.Context, s *mcp.Session, _ json.RawMessage) (any, error) {
					if err := a.change(ctx, s, words{"清空 DNS 缓存", "Flush the DNS cache"}, "DNS", a.flushDNS); err != nil {
						return nil, err
					}
					return "Flushed.", nil
				},
			},
			a.deviceRouteTool(), // app_mcp_devices.go
		},
	}
	srv.Tools = append(srv.Tools, a.gatewayTools()...)  // app_mcp_gateway.go
	srv.Tools = append(srv.Tools, a.providerTools()...) // app_mcp_providers.go
	srv.Instructions += "\n\n" + gatewayInstructions
	srv.Tools = append(srv.Tools, a.routeGroupTools()...) // app_mcp_groups.go
	srv.Tools = append(srv.Tools, a.skinTools()...)       // app_mcp_skins.go
	return srv
}

// ruleFor is the user's rule a target names: one with that value (and
// kind, when given), else the rule add_rule would have made of it.
func (a *App) ruleFor(kind, target string) (routes.UserRule, error) {
	rules := a.settings.Get().Rules
	for _, r := range rules {
		if strings.EqualFold(r.Value, strings.TrimSpace(target)) && (kind == "" || kind == r.Kind) {
			return r, nil
		}
	}
	r, err := parseTarget(kind, target, "")
	if err != nil {
		return r, err
	}
	if i := slices.IndexFunc(rules, r.Same); i >= 0 {
		return rules[i], nil
	}
	return r, fmt.Errorf("no rule for %s (%s)", r.Value, r.Kind)
}

// settingsPatch checks an agent's changes and gives them as JSON to decode
// onto the settings.
// The policy itself is the user's: local says the user is who asks, and
// confirmed that they confirmed it at a terminal, which loosening it needs.
func (a *App) settingsPatch(changes map[string]json.RawMessage, local, confirmed bool) ([]byte, error) {
	if len(changes) == 0 {
		return nil, errors.New("no changes given")
	}
	st := a.settings.Get()
	ok := editable(st)
	for k, v := range changes {
		switch {
		case k == "mcpPolicy" && local:
			if err := policyChange(st.Policy(), v, confirmed); err != nil {
				return nil, err
			}
		case slices.Contains(notEditable, k):
			return nil, fmt.Errorf("%s can't be changed here (%s)", k, map[string]string{
				"mcpPolicy": "only the user sets it, in Settings > MCP", "rules": "use add_rule and remove_rule",
				"mode": "use set_mode", "systemProxy": "use set_takeover", "tun": "use set_takeover", "paused": "use set_takeover",
				"importedRouting": "use set_routing_source",
			}[k])
		case !slices.Contains(ok, k):
			return nil, fmt.Errorf("unknown setting %q; get_settings lists them", k)
		}
	}
	b, err := json.Marshal(changes)
	if err != nil {
		return nil, err
	}
	// The types must fit before anything is shown to the user.
	old := st.Clone()
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("bad value: %w", err)
	}
	// Looked for in what was read, as JSON may write the dots escaped.
	for k := range changes {
		if strings.Count(secretRaw(st, k), hiddenSecret) > strings.Count(secretRaw(old, k), hiddenSecret) {
			return nil, fmt.Errorf("%s: give the real value, not the hidden one, or leave it out to keep what is saved", k)
		}
	}
	return b, nil
}

// policyChange lets the user's own command change the policy from from to
// the value v: tightening it always, loosening it only when confirmed.
// A command on cli.sock is the user's unless its environment names an
// agent, and an agent that runs bowel through `docker exec` or `ssh`
// arrives without its environment; what it can't do as well is type the
// confirmation at a terminal of its own (app_cli.go).
func policyChange(from string, v json.RawMessage, confirmed bool) error {
	var to string
	if json.Unmarshal(v, &to) != nil || !settings.PolicyLooser(from, to) || confirmed {
		return nil // a value that is no policy is refused by Validate
	}
	return fmt.Errorf(i18n.T("只有用户能放宽 agent 的权限（mcpPolicy %s → %s），而且要在终端里确认：在用户自己的终端里执行 `bowel settings set mcpPolicy %s`（Docker 用 `docker exec -it`，SSH 用 `ssh -t`），或用 `bowel tui`，或在应用的 设置 > MCP 里修改。",
		"Only the user can let agents do more (mcpPolicy %s → %s), and confirms it at a terminal: `bowel settings set mcpPolicy %s` in a terminal of their own (`docker exec -it` in Docker, `ssh -t` over SSH), `bowel tui`, or Settings > MCP in the app."), from, to, to)
}

// ipv6Report is the IPv6 setting and what it comes to on this network.
func (a *App) ipv6Report() map[string]any {
	mode, found := a.settings.Get().IPv6, a.devEnv().IPv6
	return map[string]any{"mode": string(mode), "enabled": mode.Enabled(found.Usable), "found": found}
}

// settingChoices are the values of the settings that take one of a few.
func settingChoices() map[string][]string {
	return map[string][]string{
		"ipv6": core.IPv6Modes, "language": i18n.Languages, "appearance": settings.Appearances, "borders": settings.BorderStyles, "skin": settings.SkinIDs(),
		"logLevel": settings.LogLevels, "mode": {"rule", "global", "direct"}, "mcpPolicy": settings.MCPPolicies,
		"dnsMode": core.DNSModes, "tunStack": core.TunStacks, "findProcess": core.FindProcess, "fingerprint": core.Fingerprints,
	}
}

func (a *App) whitelistEdit(ctx context.Context, s *mcp.Session, raw json.RawMessage, add bool) (any, error) {
	var p struct {
		List    string   `json:"list"`
		Entries []string `json:"entries"`
	}
	if err := mcp.Args(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Entries) == 0 {
		return nil, errors.New("no entries given")
	}
	if p.List == "direct" {
		if err := a.rulesEditable(); err != nil {
			return nil, err
		}
	}
	what := words{"加入白名单", "Add to a whitelist"}
	if !add {
		what = words{"移出白名单", "Remove from a whitelist"}
	}
	var edit func(*settings.Settings) error
	var rules []routes.UserRule
	switch p.List {
	case "direct":
		for _, e := range p.Entries {
			var r routes.UserRule
			var err error
			if add {
				r, err = parseTarget("", e, "direct")
			} else {
				r, err = a.ruleFor("", e)
				if err == nil && r.Route != "direct" {
					err = fmt.Errorf("%s goes to %s, not direct; remove_rule takes it out", r.Value, r.Route)
				}
			}
			if err != nil {
				return nil, err
			}
			rules = append(rules, r)
		}
		edit = func(st *settings.Settings) error {
			for _, r := range rules {
				if add {
					st.Rules = routes.Upsert(st.Rules, r)
				} else {
					st.Rules = routes.Remove(st.Rules, r)
				}
			}
			return nil
		}
	case "bypass", "lan":
		var entries []string
		for _, e := range p.Entries {
			if e = strings.TrimSpace(e); e != "" {
				entries = append(entries, e)
			}
		}
		list := func(st *settings.Settings) *[]string {
			if p.List == "bypass" {
				return &st.Bypass
			}
			return &st.LanAllowedIPs
		}
		if !add {
			st := a.settings.Get()
			cur := *list(&st)
			for _, e := range entries {
				if !slices.Contains(cur, e) {
					return nil, fmt.Errorf("%s is not in %s", e, p.List)
				}
			}
		}
		edit = func(st *settings.Settings) error {
			l := list(st)
			for _, e := range entries {
				if add && !slices.Contains(*l, e) {
					*l = append(*l, e)
				} else if !add {
					*l = slices.DeleteFunc(*l, func(x string) bool { return x == e })
				}
			}
			return nil
		}
	default:
		return nil, fmt.Errorf("unknown whitelist %q (%s)", p.List, strings.Join(whitelists, ", "))
	}
	diff, err := a.changeSettings(ctx, s, what, edit)
	if err != nil {
		return nil, err
	}
	out := a.whitelistView(a.settings.Get())
	if diff == nil {
		out["note"] = "Nothing to change."
	} else {
		out["changed"] = diff
		closed := 0
		for _, r := range rules {
			keep := ""
			if add {
				keep = r.Route
			}
			closed += a.reroute(r, keep)
		}
		if p.List == "direct" {
			out["closedConnections"] = closed
		}
	}
	return out, nil
}

const mcpInstructions = `Bowel is the user's client for the mihomo proxy core, on their computer or on a server; get_status's headless is true when it runs with no window (a daemon, or a container). Providers supply nodes; routes are kinds of traffic (default, ai, media, dev, direct), each proxied route using one node or picking the fastest itself ("auto"). The user's own rules come before the built-in ones.

Read freely: get_status first, then get_settings, list_routes, list_rules, explain, list_connections, get_logs, get_whitelists, get_dev_network.

Changes (set_mode, set_takeover, retake_system_proxy, select_node, lock_route, add_rule, remove_rule, whitelist_add/remove, update_settings, update_providers, flush_dns) follow the user's policy: by default Bowel asks the user in a dialog, which may take a while; they may also be always allowed or always refused. A refusal is the user's decision: don't retry it, tell the user. Prefer the narrowest change: to send a site somewhere, add_rule; to let a site skip the proxy, whitelist_add to direct.

Route groups are set up here as in the window: list_route_groups reads them with their strategies and test sites; create_route_group, rename_route_group, move_route_group, delete_route_group, set_route_strategy, set_route_sites and set_routing_source (Bowel's routing or an imported config's) are changes as above. A new group takes traffic once add_rule sends some to it, in its place in the list: groups are tried from the top.

Bowel's look is a skin, a small data file you can write: get_skin_guide says how, read_skin gives an existing one to start from, preview_skin draws yours without changing anything, and use_skin keeps it and puts it on (a change as above; previous goes back). No source code is needed. Look at the preview before you put a skin on.`

var mcpStop context.CancelFunc

// startMCP serves the tools for the app's life, on the socket and, when
// BOWEL_MCP_HTTP asks, over HTTP; stopMCP ends that, taking both away.
func (a *App) startMCP() {
	if !desktopServices() {
		// No other program on a phone can start or reach it: a phone has
		// no MCP, and its settings don't offer it (phoneSections).
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	mcpStop = cancel
	go a.serveMCP(ctx)
	go a.serveMCPHTTP(ctx)
}

func stopMCP() {
	if mcpStop != nil {
		mcpStop()
	}
}

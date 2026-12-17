package main

// A small web server on the local network that takes a subscription or node
// link from another device's browser: a phone scans the address a TV shows,
// pastes a link and sends it, and it is added as a pasted one is. With a
// panel (tvreceive_settings.go) it serves a page of forms instead, for what
// is slow to type with a remote. The Flutter app's LinkReceiver
// (mobile/flutter/lib/app/receive.dart), carried over as it was.
//
// It listens only on the LAN address it is given, on a port the system
// picks, and answers only on a path holding a random token, so nothing else
// on the network can send it anything without seeing the screen. It takes
// only link text, a few KB at most, and stops after a link is added, on
// stop, after its timeout, and after maxMisses requests for any other path,
// so the token can't be guessed by trying. With a panel it stops its timeout
// after the last request, not after the first thing done.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"html"
	"io"
	"math/big"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/provider"
)

// recvEnd is why a linkReceiver is no longer listening.
type recvEnd int

const (
	recvLive    recvEnd = iota // still listening, or not started
	recvAdded                  // a link was added
	recvClosed                 // its window closed, or the app left
	recvTimeout                // nothing came for its timeout
	recvLocked                 // too many requests for other paths
)

// recvPanel is what a linkReceiver serves in place of its one link field: a
// page of forms, each posted back to it.
type recvPanel interface {
	// title is the page's heading.
	title() string
	// body is the forms, as HTML, with the part open names (a form's "at")
	// open: the one a form was just sent from. Everything in it that came
	// from elsewhere (names, values) is escaped by the panel.
	body(open string) string
	// submit does what a posted form asks: what to say, and whether it went
	// wrong.
	submit(form url.Values) (msg string, bad bool)
}

// linkReceiver is the server; its state is read with state.
type linkReceiver struct {
	// onLink adds a link the way a pasted one is added: nil when it was
	// added, otherwise why not, which the sending page shows. Exactly one
	// of onLink and panel is set.
	onLink    func(link string) error
	panel     recvPanel
	timeout   time.Duration
	maxBody   int64
	maxMisses int
	// changed hears every change of state, on the server's goroutines.
	changed func()

	// token is the path's secret: 8 characters from 31 that read
	// unambiguously, about 40 bits, short enough to type off a TV. With
	// maxMisses tries before the receiver stops, a guess succeeds once in
	// 50 billion.
	token string

	mu      sync.Mutex
	srv     *http.Server
	url     string
	adding  bool
	expired bool
	misses  int
	end     recvEnd
	started bool
	lastErr string // the last link not added and why; with a panel, the last form gone wrong
	lastMsg string // with a panel, what the last form done said
	stopsAt time.Time
	timer   *time.Timer
	flash   *recvFlash // what the page says next, once
	at      string     // the part of the page the last form came from
}

type recvFlash struct {
	msg string
	bad bool
}

// recvState is what the window shows of a receiver.
type recvState struct {
	URL       string
	Listening bool
	Adding    bool
	End       recvEnd
	LastErr   string
	LastMsg   string
	StopsAt   time.Time
}

func newLinkReceiver(onLink func(string) error, panel recvPanel, timeout time.Duration) *linkReceiver {
	r := &linkReceiver{onLink: onLink, panel: panel, timeout: timeout, maxBody: 16 << 10, maxMisses: 20, token: recvToken()}
	if panel != nil {
		r.maxBody = 256 << 10
	}
	return r
}

const recvAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func recvToken() string {
	b := make([]byte, 8)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(recvAlphabet))))
		if err != nil {
			panic(err) // crypto/rand does not fail
		}
		b[i] = recvAlphabet[n.Int64()]
	}
	return string(b)
}

func (r *linkReceiver) state() recvState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return recvState{URL: r.url, Listening: r.srv != nil, Adding: r.adding, End: r.end, LastErr: r.lastErr, LastMsg: r.lastMsg, StopsAt: r.stopsAt}
}

func (r *linkReceiver) notify() {
	if r.changed != nil {
		r.changed()
	}
}

// arm starts the timeout anew; r.mu is held.
func (r *linkReceiver) arm() {
	if r.timer != nil {
		r.timer.Stop()
	}
	r.timer = time.AfterFunc(r.timeout, r.expire)
	r.stopsAt = time.Now().Add(r.timeout)
}

// start listens on host, an address lanIPv4 chose, and returns the address
// to open.
func (r *linkReceiver) start(host string) (string, error) {
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return "", errors.New("a receiver starts once")
	}
	r.started = true
	r.mu.Unlock()
	ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return "", err
	}
	srv := &http.Server{Handler: r, IdleTimeout: 20 * time.Second, ReadHeaderTimeout: 10 * time.Second, ErrorLog: nil}
	port := ln.Addr().(*net.TCPAddr).Port
	u := "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/" + r.token
	r.mu.Lock()
	r.srv, r.url = srv, u
	r.arm()
	r.mu.Unlock()
	go srv.Serve(ln)
	r.notify()
	return u, nil
}

// stop stops listening. Safe to call at any time and more than once.
func (r *linkReceiver) stop(why recvEnd) {
	r.mu.Lock()
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	srv := r.srv
	r.srv = nil
	if srv == nil {
		if !r.started && r.end == recvLive {
			r.started, r.end = true, why // never to start
		}
		r.mu.Unlock()
		return
	}
	if r.end == recvLive {
		r.end = why
	}
	r.mu.Unlock()
	r.notify()
	// Close, not Shutdown: the answer of the request that stops it is out
	// already, and a phone's open connection must not keep it listening.
	go srv.Close()
}

func (r *linkReceiver) expire() {
	r.mu.Lock()
	// A link being added finishes first; its answer stops the receiver.
	if r.adding {
		r.expired = true
		r.mu.Unlock()
		return
	}
	r.mu.Unlock()
	r.stop(recvTimeout)
}

func (r *linkReceiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	if req.URL.Path != "/"+r.token {
		// Browsers ask for an icon on their own; that is no guess.
		guess := req.URL.Path != "/favicon.ico"
		r.answer(w, 404, r.page(recvPageOpts{msg: i18n.T("这个地址已失效，请在设备上重新打开。", "This address no longer works. Open it again on the device."), bad: true, noForm: true}))
		if guess {
			r.mu.Lock()
			r.misses++
			locked := r.misses >= r.maxMisses
			r.mu.Unlock()
			if locked {
				r.stop(recvLocked)
			}
		}
		return
	}
	if p := r.panel; p != nil {
		// used: it stays a while longer
		r.mu.Lock()
		if r.srv != nil && !r.adding {
			r.arm()
		}
		r.mu.Unlock()
		switch req.Method {
		case http.MethodGet, http.MethodHead:
			r.mu.Lock()
			f, at := r.flash, r.at
			r.flash = nil
			r.mu.Unlock()
			o := recvPageOpts{title: p.title(), noForm: true, body: p.body(at)}
			if f != nil {
				o.msg, o.bad = f.msg, f.bad
			}
			r.answer(w, 200, r.page(o))
		case http.MethodPost:
			r.postForm(w, req, p)
		default:
			h.Set("Allow", "GET, POST")
			r.answer(w, 405, r.page(recvPageOpts{title: p.title(), msg: i18n.T("这里只收表单", "This only takes its own forms"), bad: true, noForm: true}))
		}
		return
	}
	switch req.Method {
	case http.MethodGet, http.MethodHead:
		r.answer(w, 200, r.page(recvPageOpts{}))
	case http.MethodPost:
		r.post(w, req)
	default:
		h.Set("Allow", "GET, POST")
		r.answer(w, 405, r.page(recvPageOpts{msg: i18n.T("这里只收订阅链接或节点链接", "This only takes a subscription or node link"), bad: true}))
	}
}

func mimeOf(req *http.Request) string {
	m, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	return m
}

// read is a request's body, at most maxBody bytes; ok is false when it was
// longer, once tooLong has gone out.
func (r *linkReceiver) read(w http.ResponseWriter, req *http.Request, tooLong string) ([]byte, bool) {
	if req.ContentLength > r.maxBody {
		w.Header().Set("Connection", "close")
		r.answer(w, 413, tooLong)
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(req.Body, r.maxBody+1))
	if err != nil || int64(len(b)) > r.maxBody {
		w.Header().Set("Connection", "close")
		r.answer(w, 413, tooLong)
		return nil, false
	}
	return b, true
}

// postForm takes a posted form, does it, and sends the browser back to the
// page, which says how it went: a reload then asks for the page, not the
// form again.
func (r *linkReceiver) postForm(w http.ResponseWriter, req *http.Request, p recvPanel) {
	refused := r.page(recvPageOpts{title: p.title(), msg: i18n.T("这里只收表单", "This only takes its own forms"), bad: true, noForm: true})
	if mimeOf(req) != "application/x-www-form-urlencoded" {
		r.answer(w, 415, refused)
		return
	}
	b, ok := r.read(w, req, r.page(recvPageOpts{title: p.title(), msg: i18n.T("内容太长", "Too long"), bad: true, noForm: true}))
	if !ok {
		return
	}
	form, err := url.ParseQuery(string(b))
	if err != nil {
		r.answer(w, 400, refused)
		return
	}
	r.mu.Lock()
	if r.adding || r.srv == nil {
		r.at = form.Get("at")
		r.flash = &recvFlash{i18n.T("上一项还没做完，请稍等再试", "Still doing the last one. Wait a moment and try again."), true}
		r.mu.Unlock()
		r.back(w, req, form.Get("at"))
		return
	}
	r.adding = true
	r.mu.Unlock()
	r.notify()
	msg, bad := p.submit(form)
	r.mu.Lock()
	r.adding = false
	r.flash = &recvFlash{msg, bad}
	r.at = form.Get("at")
	r.lastMsg = msg
	r.lastErr = ""
	if bad {
		r.lastErr = msg
	}
	expired := r.expired
	if !expired && r.srv != nil {
		r.arm()
	}
	r.mu.Unlock()
	r.notify()
	r.back(w, req, form.Get("at"))
	if expired {
		r.stop(recvTimeout)
	}
}

var recvAnchor = regexp.MustCompile(`^[a-z]{1,16}$`)

// back sends the browser to the page, at the section at when it names one.
func (r *linkReceiver) back(w http.ResponseWriter, req *http.Request, at string) {
	anchor := ""
	if recvAnchor.MatchString(at) {
		anchor = "#" + at
	}
	w.Header().Set("Location", "/"+r.token+anchor)
	w.WriteHeader(http.StatusSeeOther)
}

func (r *linkReceiver) post(w http.ResponseWriter, req *http.Request) {
	only := i18n.T("这里只收订阅链接或节点链接", "This only takes a subscription or node link")
	tooLong := r.page(recvPageOpts{msg: i18n.T("内容太长，这里只收订阅链接或节点链接", "Too long: this only takes a subscription or node link"), bad: true})
	m := mimeOf(req)
	if req.ContentLength <= r.maxBody && m != "application/x-www-form-urlencoded" && m != "text/plain" {
		r.answer(w, 415, r.page(recvPageOpts{msg: only, bad: true}))
		return
	}
	b, ok := r.read(w, req, tooLong)
	if !ok {
		return
	}
	raw := string(b)
	if m != "text/plain" {
		form, err := url.ParseQuery(raw)
		if err != nil {
			r.answer(w, 400, r.page(recvPageOpts{msg: only, bad: true}))
			return
		}
		raw = form.Get("link")
	}
	link, ok := cleanLink(raw)
	if !ok {
		keep := raw
		if len(keep) > 2048 {
			keep = ""
		}
		r.answer(w, 400, r.page(recvPageOpts{msg: i18n.T("这不是订阅链接或节点链接", "That isn't a subscription or node link"), bad: true, link: keep}))
		return
	}
	r.mu.Lock()
	if r.adding || r.srv == nil {
		r.mu.Unlock()
		r.answer(w, 409, r.page(recvPageOpts{msg: i18n.T("正在添加上一个链接，请稍等", "Still adding the last link. Wait a moment."), bad: true, link: link}))
		return
	}
	r.adding, r.lastErr = true, ""
	r.mu.Unlock()
	r.notify()
	err := r.onLink(link)
	r.mu.Lock()
	r.adding = false
	expired := r.expired
	if err != nil {
		r.lastErr = err.Error()
	}
	r.mu.Unlock()
	if err == nil {
		r.answer(w, 200, r.page(recvPageOpts{msg: i18n.T("已添加到 Bowel，可以关掉这个页面了。", "Added to Bowel. You can close this page."), noForm: true}))
		r.stop(recvAdded)
		return
	}
	r.notify()
	r.answer(w, 422, r.page(recvPageOpts{msg: fmt.Sprintf(i18n.T("没有添加：%s", "Not added: %s"), err), bad: true, link: link}))
	if expired {
		r.stop(recvTimeout)
	}
}

func (r *linkReceiver) answer(w http.ResponseWriter, status int, page string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	io.WriteString(w, page)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

type recvPageOpts struct {
	title, msg string
	bad        bool
	noForm     bool
	link       string
	body       string
}

// page is the sending page: a form with one field, or a panel's forms in
// body. No scripts, nothing fetched.
func (r *linkReceiver) page(o recvPageOpts) string {
	e := html.EscapeString
	note := ""
	if o.msg != "" {
		cls := "ok"
		if o.bad {
			cls = "bad"
		}
		note = `<p class="note ` + cls + `" role="status">` + e(o.msg) + `</p>`
	}
	fields := ""
	if !o.noForm {
		fields = `<form method="post"><label for="l">` + e(i18n.T("订阅链接或节点链接", "Subscription or node link")) + `</label>` +
			`<textarea id="l" name="link" rows="5" maxlength="` + strconv.FormatInt(r.maxBody, 10) + `" required autofocus autocapitalize="off" autocomplete="off" spellcheck="false" placeholder="https://…  vmess://…">` + e(o.link) + `</textarea>` +
			`<button>` + e(i18n.T("发送到这台设备", "Send to this device")) + `</button></form>`
	}
	title := o.title
	if title == "" {
		title = i18n.T("发送到 Bowel", "Send to Bowel")
	}
	return `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<title>Bowel</title><style>` + recvCSS + `</style></head><body><main><h1>` + e(title) + `</h1>` + note + fields + o.body + `</main></body></html>`
}

const recvCSS = `body{font:16px/1.45 system-ui,sans-serif;margin:0;padding:24px 16px;background:#f6f4ef;color:#1d1c1a}` +
	`main{max-width:480px;margin:0 auto}h1{font-size:22px;margin:0 0 6px}` +
	`label{display:block;margin:16px 0 6px;color:#5d5a55}` +
	`textarea,input,select{box-sizing:border-box;width:100%;font:15px/1.4 ui-monospace,monospace;padding:10px;border:1px solid #ccc8bf;border-radius:10px;background:#fff;color:inherit}` +
	`select,input[type=text],input[type=password],input[type=number]{font-family:inherit;min-height:44px}` +
	`button{margin-top:12px;width:100%;padding:13px;font:inherit;font-weight:600;border:0;border-radius:10px;background:#1d1c1a;color:#fff}` +
	`.ok{color:#22703a}.bad{color:#b3261e}` +
	`details{border-top:1px solid #dcd8cf;padding:4px 0 14px}details:last-of-type{border-bottom:1px solid #dcd8cf}` +
	`summary{cursor:pointer;padding:12px 0;font-weight:600;font-size:18px}` +
	`h2{font-size:15px;margin:18px 0 0;color:#5d5a55}p.sub,small{display:block;color:#7a766e;font-size:13px;margin:4px 0 0}` +
	`label.check{display:flex;gap:10px;align-items:center;color:inherit}label.check input{width:22px;height:22px;flex:none}` +
	`.row{display:flex;gap:8px;align-items:flex-end}.row>*{flex:1}.row button{flex:none;width:auto;padding:12px 16px}` +
	`.note{white-space:pre-line;position:sticky;top:0;padding:10px 12px;border-radius:10px;background:#ebe7de;margin:8px 0}` +
	`ul.list{margin:6px 0 0;padding-left:20px;font-size:14px}` +
	`@media(prefers-color-scheme:dark){body{background:#161513;color:#eceae4}textarea,input,select{background:#22211e;border-color:#3a3833}button{background:#eceae4;color:#161513}.ok{color:#7fd197}.bad{color:#ff8a80}label,h2{color:#aaa69d}label.check{color:inherit}details{border-color:#3a3833}.note{background:#26241f}p.sub,small{color:#8d897f}}`

var recvLinkWord = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.\-]{0,15}://\S+$`)

// cleanLink is the links in what was sent, one a line, unless it is not all
// links: a subscription's address or node links, nothing else.
func cleanLink(raw string) (string, bool) {
	words := strings.Fields(raw)
	if len(words) == 0 || len(words) > 500 {
		return "", false
	}
	for _, w := range words {
		if !recvLinkWord.MatchString(w) {
			return "", false
		}
	}
	return strings.Join(words, "\n"), true
}

// recvAddLink adds a link sent from a phone as a pasted one is added. A
// bowel://add-provider link adds its subscription; a bowel://add-pack link
// is refused: the TV has no pack import.
func (a *App) recvAddLink(link string) error {
	if strings.HasPrefix(strings.ToLower(link), provider.LinkScheme+":") && !strings.ContainsAny(link, "\n") {
		l, err := provider.ParseAddLink(link)
		if err != nil {
			return err
		}
		if l.Kind == provider.LinkPack {
			return errors.New(i18n.T("在电视上还不能导入服务包，请在电脑或手机上打开这个链接", "Service packs can't be imported on a TV yet: open this link on a computer or phone"))
		}
		link = l.URL
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, err := a.addProvider(ctx, link)
	return err
}

// pickLAN is the best of addrs for a phone beside this device to reach it
// at: a private IPv4 address before a public one, never loopback,
// link-local, the VPN's (198.18.0.0/15, where its fake IPs are too) or
// CGNAT's (Tailscale's among them). The Flutter app's pickLanAddress, for
// the addresses Go reads where it can (tv_other.go).
func pickLAN(addrs []net.IP) string {
	best, rank := "", 9
	for _, ip := range addrs {
		v4 := ip.To4()
		if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsMulticast() || v4[0] == 0 || v4[0] >= 224 {
			continue
		}
		if v4[0] == 198 && v4[1]&0xfe == 18 || v4[0] == 100 && v4[1]&0xc0 == 64 {
			continue
		}
		r := 1
		if v4.IsPrivate() {
			r = 0
		}
		if r < rank {
			best, rank = v4.String(), r
		}
	}
	return best
}

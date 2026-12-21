package main

// 附近的 Bowel: this Bowel's configuration sent to another on the same
// network, and theirs taken here once the person says so (internal/nearby).
// The server and the announcement run as long as the app does; an offer
// brings the window up and asks: merge, overwrite or no.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/oboo/moho/internal/backup"
	"github.com/oboo/moho/internal/configmerge"
	"github.com/oboo/moho/internal/i18n"
	"github.com/oboo/moho/internal/nearby"
	"github.com/oboo/moho/internal/nearby/dnssd"
	"github.com/oboo/moho/internal/nowindow"
	"github.com/oboo/moho/internal/settings"
)

// nearbyRun is the server and the announcement while the app runs.
type nearbyRun struct {
	mu   sync.Mutex
	srv  *nearby.Server
	adv  dnssd.Advertiser
	stop chan struct{}
	// shown is what was last announced: the name and the addresses, so a
	// change of either announces again.
	shown string
}

var nearbyHere nearbyRun

// startNearby serves offers and announces this Bowel, and keeps the
// announcement up as the network and the name change.
func (a *App) startNearby() {
	// Not on a port the core is to listen on (the guides' own example of an
	// extra port is 7901): this starts before the core does and would take
	// it. The announcement and the link carry whichever port it is.
	a.startNearbyOn(nearbyStartPort(a.settings.Get()))
}

// nearbyStartPort is the port to take offers on: the usual one, or any free
// one when the core is to listen there.
func nearbyStartPort(s settings.Settings) int {
	if slices.Contains(listenPorts(s), nearby.DefaultPort) {
		return 0
	}
	return nearby.DefaultPort
}

// nearbyYield moves the server off port, which the core is about to be
// given, and reports whether it was there.
func (a *App) nearbyYield(port int) bool {
	if port == 0 || nearbyPort() != port {
		return false
	}
	stopNearby()
	a.startNearbyOn(0)
	return true
}

func (a *App) startNearbyOn(port int) {
	a.nearbyID()
	r := &nearbyHere
	srv := &nearby.Server{Self: a.nearbySelf, Receive: a.nearbyReceive}
	if _, err := srv.Start(port); err != nil {
		log.Println("nearby:", err)
		return
	}
	r.mu.Lock()
	r.srv, r.stop, r.shown = srv, make(chan struct{}), "" // announced again, at this port
	stop := r.stop
	r.mu.Unlock()
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			a.nearbyAnnounce(false)
			select {
			case <-stop:
				return
			case <-t.C:
			}
		}
	}()
}

// nearbyAnnounce announces this Bowel again if its name or addresses
// changed since, or always with force.
func (a *App) nearbyAnnounce(force bool) {
	r := &nearbyHere
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.srv == nil {
		return
	}
	self := a.nearbySelf()
	var ips []string
	for _, ifc := range dnssd.Interfaces() {
		for _, ip := range ifc.IPs {
			ips = append(ips, ip.String())
		}
	}
	slices.Sort(ips)
	shown := self.Name + "|" + strings.Join(ips, ",")
	if shown == r.shown && !force {
		return
	}
	r.shown = shown
	if err := r.adv.Advertise(self, r.srv.Port()); err != nil {
		log.Println("nearby: announce:", err)
	}
}

// stopNearby withdraws the announcement and stops the server, letting an
// offer waiting go.
func stopNearby() {
	r := &nearbyHere
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop != nil {
		close(r.stop)
		r.stop = nil
	}
	r.adv.Stop()
	if r.srv != nil {
		_ = r.srv.Close()
		r.srv = nil
	}
}

// nearbyPort is where offers are taken, 0 when they aren't.
func nearbyPort() int {
	r := &nearbyHere
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.srv == nil {
		return 0
	}
	return r.srv.Port()
}

// nearbyID makes this install's id once.
func (a *App) nearbyID() string {
	if id := a.settings.Get().Nearby.ID; id != "" {
		return id
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	if _, err := a.settings.Update(func(s *settings.Settings) {
		if s.Nearby.ID == "" {
			s.Nearby.ID = id
		}
	}); err != nil {
		log.Println("nearby: id:", err)
	}
	return a.settings.Get().Nearby.ID
}

// nearbySelf is this Bowel as the others see it.
func (a *App) nearbySelf() nearby.Device {
	n := a.settings.Get().Nearby
	name := strings.TrimSpace(n.Name)
	if name == "" {
		name = computerName()
	}
	return nearby.Device{ID: n.ID, Name: name, Kind: nearbyKind(), Version: mygo.App.Version()}
}

// setNearbyName renames this Bowel for the others; "" is the computer's
// name.
func (a *App) setNearbyName(name string) error {
	name = strings.TrimSpace(name)
	if name == computerName() {
		name = ""
	}
	name = nearby.ShortName(name)
	if _, err := a.settings.Update(func(s *settings.Settings) { s.Nearby.Name = name }); err != nil {
		return err
	}
	go a.nearbyAnnounce(true)
	return nil
}

func nearbyKind() string {
	if k := nearbyHostKind(); k != "" {
		return k
	}
	switch runtime.GOOS {
	case "darwin":
		return nearby.KindMac
	case "windows":
		return nearby.KindWindows
	}
	return nearby.KindLinux
}

var computerName = sync.OnceValue(func() string {
	if s := hostDeviceName(); s != "" {
		return s
	}
	if runtime.GOOS == "darwin" {
		if out, err := nowindow.Command("scutil", "--get", "ComputerName").Output(); err == nil {
			if s := strings.TrimSpace(string(out)); s != "" {
				return s
			}
		}
	}
	if s := os.Getenv("COMPUTERNAME"); runtime.GOOS == "windows" && s != "" {
		return s
	}
	h, _ := os.Hostname()
	h = strings.TrimSuffix(strings.TrimSuffix(h, ".local"), ".lan")
	if h == "" {
		return "Bowel"
	}
	return h
})

// nearbyBrowse is who is on the network now, for wait.
func (a *App) nearbyBrowse(ctx context.Context, wait time.Duration) []nearby.Device {
	return dnssd.Browse(ctx, a.nearbySelf().ID, wait)
}

// nearbyBundle is this configuration as an offer carries it.
func (a *App) nearbyBundle() ([]byte, error) {
	b, err := a.configBundle()
	if err != nil {
		return nil, err
	}
	return backup.Encode(b, "")
}

// nearbySend offers this configuration to the Bowel at addr and waits for
// the answer there.
func (a *App) nearbySend(ctx context.Context, addr, via string) (nearby.Answer, error) {
	data, err := a.nearbyBundle()
	if err != nil {
		return "", err
	}
	return nearby.Send(ctx, addr, a.nearbySelf(), data, via)
}

// nearbyReceive asks the person here about an offer: the window comes up
// with what it holds, and waits. Taken, it is imported as they chose.
func (a *App) nearbyReceive(ctx context.Context, o nearby.Offer) (nearby.Answer, error) {
	u := a.uiRef()
	if u == nil && a.hasGUI() {
		mygo.RunOnMain(func() { u = a.interfaceUp() }) // 轻量模式 let it go
	}
	if u == nil || a.isQuitting() {
		return nearby.Reject, nil
	}
	items, _ := a.providers.Snapshot()
	sum, err := nearby.Summarize(o.Decoded, items)
	if err != nil {
		return nearby.Reject, nil
	}
	reply := make(chan nearby.Answer, 1)
	ask := &nearbyAsk{from: o.From, via: o.Via, sum: sum, mode: configmerge.Compatible, reply: reply}
	log.Printf("nearby: an offer from %s (%s)", o.From.Name, o.From.Addr)
	u.nearbyUpdate(func() { u.near.ask.Set(ask) })
	mygo.RunOnMain(a.showWindow)
	var ans nearby.Answer
	select {
	case ans = <-reply:
	case <-ctx.Done():
		u.nearbyUpdate(func() {
			if u.near.ask.Peek() == ask {
				u.near.ask.Set(nil)
				u.toast(i18n.T("对方撤回了发来的配置", "The sender withdrew the configuration"))
			}
		})
		return "", ctx.Err()
	}
	if !ans.Taken() {
		return ans, nil
	}
	f, err := os.CreateTemp("", "bowel-nearby-*."+backup.Ext) // 0600
	if err != nil {
		return ans, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, err = f.Write(o.Bundle)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		mode := configmerge.Compatible
		if ans == nearby.Overwrite {
			mode = configmerge.Overwrite
		}
		err = a.importConfigMode(tmp, "", mode)
	}
	if err != nil {
		u.toast(err.Error())
		return ans, err
	}
	if ans == nearby.Overwrite {
		u.toast(fmt.Sprintf(i18n.T("已换成 %s 的配置", "Now using %s's configuration"), o.From.Name))
	} else {
		u.toast(fmt.Sprintf(i18n.T("已合并 %s 的配置", "Merged %s's configuration"), o.From.Name))
	}
	return ans, nil
}

// nearbyLink is the QR link a phone scans to send here, "" with no local
// network. The Wi-Fi's address is preferred to a cable's: the phone is on
// the Wi-Fi.
func nearbyLink() string {
	port := nearbyPort()
	ip := primaryLAN()
	if port == 0 || !ip.IsValid() {
		return ""
	}
	return nearby.Link(nearby.HostPort(ip.String(), port))
}

// primaryLAN is this machine's address on the local network.
func primaryLAN() netip.Addr {
	ifs := dnssd.Interfaces()
	if len(ifs) == 0 {
		return netip.Addr{}
	}
	best := ifs[0]
	for _, ifc := range ifs {
		if wifiInterface(ifc.Net.Name) {
			best = ifc
			break
		}
	}
	return best.IPs[0]
}

// nearbyNetwork says which network this is, for the label at the top: the
// Wi-Fi's name where the system tells it, else the addresses' range.
func nearbyNetwork() (wifi, lan string) {
	ip := primaryLAN()
	if !ip.IsValid() {
		return "", ""
	}
	b := ip.As4()
	lan = netip.AddrFrom4([4]byte{b[0], b[1], b[2], 0}).String()
	lan = strings.TrimSuffix(lan, ".0") + ".x"
	return wifiName(), lan
}

// wifiInterface guesses whether an interface is the Wi-Fi by its name.
func wifiInterface(name string) bool {
	n := strings.ToLower(name)
	return n == "en0" && runtime.GOOS == "darwin" && wifiName() != "" ||
		strings.HasPrefix(n, "wl") || strings.Contains(n, "wi-fi") || strings.Contains(n, "wlan") || strings.Contains(n, "wireless")
}

var wifiCache struct {
	sync.Mutex
	at   time.Time
	name string
}

// wifiName is the Wi-Fi's name, "" when not on one or the system won't say
// (macOS hides it from apps without Location Services).
func wifiName() string {
	wifiCache.Lock()
	defer wifiCache.Unlock()
	if time.Since(wifiCache.at) < 15*time.Second {
		return wifiCache.name
	}
	wifiCache.at, wifiCache.name = time.Now(), readWifiName()
	return wifiCache.name
}

func readWifiName() string {
	run := func(name string, args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := nowindow.CommandContext(ctx, name, args...).Output()
		if err != nil {
			return ""
		}
		return string(out)
	}
	field := func(out, key string) string {
		for _, line := range strings.Split(out, "\n") {
			k, v, ok := strings.Cut(line, ":")
			if ok && strings.TrimSpace(k) == key {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	var name string
	switch runtime.GOOS {
	case "darwin":
		for _, ifc := range []string{"en0", "en1"} {
			if out := run("ipconfig", "getsummary", ifc); field(out, "InterfaceType") == "WiFi" {
				name = field(out, "SSID")
				break
			}
		}
	case "windows":
		name = field(run("netsh", "wlan", "show", "interfaces"), "SSID")
	default:
		name = strings.TrimSpace(run("iwgetid", "-r"))
	}
	if name == "<redacted>" || strings.ContainsAny(name, "\r\n") {
		return ""
	}
	return name
}

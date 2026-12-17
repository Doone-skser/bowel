package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/oboo/moho/internal/routes"
)

// A provider given as a payload (a config whose nodes are in its inline
// proxy-providers) is an inline provider of the core's, with the suffix,
// the filters and the health check a file one has, and the core loads its
// nodes under bowel's names.
func TestProviderPayload(t *testing.T) {
	payload := []map[string]any{
		{"name": "HK 01", "type": "ss", "server": "127.0.0.1", "port": 18001, "cipher": "aes-128-gcm", "password": "x"},
		{"name": "剩余流量：1 GB", "type": "ss", "server": "127.0.0.1", "port": 18002, "cipher": "aes-128-gcm", "password": "x"},
		{"name": "JP 01", "type": "ss", "server": "127.0.0.1", "port": 18003, "cipher": "aes-128-gcm", "password": "x"},
	}
	in := Input{
		Providers: []ProviderRef{{ID: "abc", Path: "/store/abc.txt", Hidden: []string{"JP 01"}, Payload: payload}},
		Routes:    routes.Template(), Mode: "rule", MixedPort: mustFree(t), LogLevel: "info", TestURL: "http://t", ProbePort: mustFree(t),
	}
	b, err := BuildConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	pv := cfg["proxy-providers"].(map[string]any)["p-abc"].(map[string]any)
	if pv["type"] != "inline" || pv["path"] != nil || len(pv["payload"].([]any)) != 3 {
		t.Fatalf("p-abc = %v", pv)
	}
	if pv["exclude-filter"] != excludeFilter(in.Providers[0]) || pv["health-check"] == nil || pv["override"] == nil {
		t.Fatalf("p-abc lost what a file provider has: %v", pv)
	}

	bin := filepath.Join("..", "..", "resources", runtime.GOOS+"-"+runtime.GOARCH, "bin", BinName)
	if _, err := os.Stat(bin); err != nil {
		t.Skip("no bundled core")
	}
	bin, _ = filepath.Abs(bin)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cfg["external-controller"] = addr
	delete(cfg, "external-controller-unix")
	b, _ = yaml.Marshal(cfg)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "-t", "-d", dir, "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-d", dir, "-f", path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	var got []string
	for ctx.Err() == nil {
		var v struct {
			Proxies []struct {
				Name string `json:"name"`
			} `json:"proxies"`
		}
		if r, err := http.Get(fmt.Sprintf("http://%s/providers/proxies/p-abc", addr)); err == nil {
			err = json.NewDecoder(r.Body).Decode(&v)
			r.Body.Close()
			if err == nil && len(v.Proxies) > 0 { // none until the core has loaded the file
				for _, p := range v.Proxies {
					got = append(got, p.Name)
				}
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if want := []string{"HK 01" + NodeSep + "abc"}; !slices.Equal(got, want) {
		t.Fatalf("the core loaded %q, want %q", got, want)
	}
}

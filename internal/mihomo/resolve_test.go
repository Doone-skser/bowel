package mihomo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestResolveName: what the core's answers to /dns/query say of a name. An
// IPv6 address counts while the core uses IPv6, a failure and a lookup that
// takes too long are no answer, and a core that isn't there says nothing.
func TestResolveName(t *testing.T) {
	const (
		found4  = `{"Status":0,"Answer":[{"type":5,"data":"b."},{"type":1,"data":"192.0.2.1"}]}`
		found6  = `{"Status":0,"Answer":[{"type":28,"data":"2001:db8::1"}]}`
		cname   = `{"Status":0,"Answer":[{"type":5,"data":"b."}]}`
		empty   = `{"Status":0}`
		missing = `{"Status":3}`
		failed  = `!all DNS requests failed`
		off     = `!DNS section is disabled`
		slow    = `slow`
	)
	for _, c := range []struct {
		name  string
		ipv6  bool
		a, a6 string
		want  NameResult
	}{
		{"address", false, found4, "", NameFound},
		{"no such name", false, missing, "", NameMissing},
		{"an alias of nothing", false, cname, "", NameMissing},
		{"servers failed", false, failed, "", NameNoAnswer},
		{"servers silent", false, slow, "", NameNoAnswer},
		{"IPv6 only, IPv6 off", false, empty, found6, NameMissing},
		{"IPv6 only, IPv6 on", true, empty, found6, NameFound},
		{"IPv6 alone answered", true, failed, found6, NameFound},
		{"neither", true, missing, missing, NameMissing},
		{"IPv6 on, servers failed", true, failed, failed, NameNoAnswer},
		{"no resolver", false, off, "", NameUnknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/configs" {
					fmt.Fprintf(w, `{"ipv6":%v}`, c.ipv6)
					return
				}
				body := c.a
				if r.URL.Query().Get("type") == "AAAA" {
					body = c.a6
				}
				if body == slow {
					<-r.Context().Done()
					return
				}
				if body != "" && body[0] == '!' {
					w.WriteHeader(http.StatusInternalServerError)
					fmt.Fprintf(w, `{"message":%q}`, body[1:])
					return
				}
				_, _ = fmt.Fprint(w, body)
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			if got := NewTCP(strings.TrimPrefix(srv.URL, "http://"), "").ResolveName(ctx, "a.example"); got != c.want {
				t.Errorf("%d, want %d", got, c.want)
			}
		})
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if got := NewTCP(strings.TrimPrefix(srv.URL, "http://"), "").ResolveName(context.Background(), "a.example"); got != NameUnknown {
		t.Errorf("no core: %d, want %d", got, NameUnknown)
	}
}

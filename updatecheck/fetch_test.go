package updatecheck_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/open-wander/updates/productfile"
	"github.com/open-wander/updates/updatecheck"
)

const (
	wanderFile = `{"product":"wander","latest":"0.2.0","release_notes_url":"https://github.com/open-wander/wander/releases/tag/wander-v0.2.0","advisories":[]}`
	rambleFile = `{"product":"ramble","latest":"0.7.0","release_notes_url":"https://github.com/open-wander/ramble/releases/tag/v0.7.0","advisories":[]}`
)

type seen struct {
	method, path, ua, ctype, body string
}

func serve(t *testing.T, status int, ctype, body string) (*updatecheck.Client, *seen, *atomic.Int32) {
	t.Helper()
	var got seen
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		b, _ := io.ReadAll(r.Body)
		got = seen{r.Method, r.URL.Path, r.Header.Get("User-Agent"), r.Header.Get("Content-Type"), string(b)}
		if ctype != "" {
			w.Header().Set("Content-Type", ctype)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return &updatecheck.Client{BaseURL: srv.URL, UserAgent: "Test/1.0", HTTPClient: srv.Client()}, &got, &hits
}

func TestLatestGET(t *testing.T) {
	c, got, _ := serve(t, 200, "application/json", rambleFile)
	f, err := c.Latest(context.Background(), "ramble")
	if err != nil {
		t.Fatal(err)
	}
	if f.Latest != "0.7.0" {
		t.Errorf("latest = %q", f.Latest)
	}
	want := seen{"GET", "/v1/ramble/latest.json", "Test/1.0", "", ""}
	if *got != want {
		t.Errorf("request = %+v, want %+v", *got, want)
	}
}

func TestCheckPOST(t *testing.T) {
	c, got, _ := serve(t, 200, "application/json; charset=utf-8", wanderFile)
	body := `{"version":"0.1.0"}`
	f, err := c.Check(context.Background(), []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if f.Product != "wander" {
		t.Errorf("product = %q", f.Product)
	}
	want := seen{"POST", "/v1/check", "Test/1.0", "application/json", body}
	if *got != want {
		t.Errorf("request = %+v, want %+v", *got, want)
	}
}

func TestCheckProductPOST(t *testing.T) {
	body := `{"version":"0.6.2","role":"cli"}`
	tests := []struct {
		product, file, path string
	}{
		{"ramble", rambleFile, "/v1/ramble/check"},
		{"wander", wanderFile, "/v1/wander/check"},
	}
	for _, tt := range tests {
		t.Run(tt.product, func(t *testing.T) {
			c, got, _ := serve(t, 200, "application/json", tt.file)
			f, err := c.CheckProduct(context.Background(), tt.product, []byte(body))
			if err != nil {
				t.Fatal(err)
			}
			if f.Product != tt.product {
				t.Errorf("product = %q", f.Product)
			}
			want := seen{"POST", tt.path, "Test/1.0", "application/json", body}
			if *got != want {
				t.Errorf("request = %+v, want %+v", *got, want)
			}
		})
	}
}

func TestCheckProductRefusesUnknownProductWithoutRequest(t *testing.T) {
	c, got, _ := serve(t, 200, "application/json", rambleFile)
	for _, p := range []string{"", "other", "Ramble", "ramble/../wander", "../check"} {
		if _, err := c.CheckProduct(context.Background(), p, []byte(`{}`)); err == nil {
			t.Errorf("%q: no error", p)
		} else if strings.Contains(err.Error(), p) && p != "" {
			t.Errorf("%q: error echoes the product: %v", p, err)
		}
	}
	if *got != (seen{}) {
		t.Errorf("a request was sent: %+v", *got)
	}
}

func TestCheckProductReplyMustMatchProduct(t *testing.T) {
	c, _, _ := serve(t, 200, "application/json", wanderFile)
	if _, err := c.CheckProduct(context.Background(), "ramble", []byte(`{}`)); err == nil {
		t.Error("a wander file was accepted as the ramble reply")
	}
}

func TestFetchErrors(t *testing.T) {
	big := wanderFile + strings.Repeat(" ", productfile.MaxSize)
	atLimit := wanderFile + strings.Repeat(" ", productfile.MaxSize-len(wanderFile))
	tests := []struct {
		name    string
		status  int
		ctype   string
		body    string
		wantErr bool
		leak    string
	}{
		{"ok", 200, "application/json", wanderFile, false, ""},
		{"exactly max size", 200, "application/json", atLimit, false, ""},
		{"oversized", 200, "application/json", big, true, ""},
		{"wrong content type", 200, "text/plain", wanderFile, true, ""},
		{"no content type", 200, "", wanderFile, true, ""},
		{"500", 500, "application/json", "SECRET-BODY", true, "SECRET-BODY"},
		{"404", 404, "application/json", "SECRET-BODY", true, "SECRET-BODY"},
		{"invalid top level", 200, "application/json", `{"product":"wander"}`, true, ""},
		{"product mismatch", 200, "application/json", rambleFile, true, ""},
		{"not json", 200, "application/json", "SECRET-BODY", true, "SECRET-BODY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, _ := serve(t, tt.status, tt.ctype, tt.body)
			_, err := c.Check(context.Background(), nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && tt.leak != "" && strings.Contains(err.Error(), tt.leak) {
				t.Errorf("error echoes the body: %v", err)
			}
		})
	}
}

func TestStatusErrorCarriesCode(t *testing.T) {
	c, _, _ := serve(t, 503, "application/json", "x")
	_, err := c.Latest(context.Background(), "wander")
	var se *updatecheck.StatusError
	if !errors.As(err, &se) || se.Code != 503 {
		t.Fatalf("err = %v", err)
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	target, _, targetHits := serve(t, 200, "application/json", wanderFile)
	redir := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.BaseURL+"/v1/wander/latest.json", http.StatusFound)
	}))
	defer redir.Close()
	follow := map[string]func(*http.Request, []*http.Request) error{
		"caller client with default redirect policy":      nil,
		"caller client that explicitly follows redirects": func(*http.Request, []*http.Request) error { return nil },
	}
	for name, policy := range follow {
		t.Run(name, func(t *testing.T) {
			hc := redir.Client()
			hc.CheckRedirect = policy
			c := &updatecheck.Client{BaseURL: redir.URL, HTTPClient: hc}
			_, err := c.Latest(context.Background(), "wander")
			var se *updatecheck.StatusError
			if !errors.As(err, &se) || se.Code != 302 {
				t.Fatalf("err = %v", err)
			}
			if n := targetHits.Load(); n != 0 {
				t.Fatalf("redirect target was hit %d times", n)
			}
		})
	}
}

func TestInvalidBaseURLRefusedBeforeDial(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	for _, base := range []string{srv.URL, "ftp://example.org", "https://user:pw@example.org", "https://", "://bad", "example.org"} {
		c := &updatecheck.Client{BaseURL: base}
		if _, err := c.Latest(context.Background(), "wander"); err == nil {
			t.Errorf("base %q accepted", base)
		}
		if _, err := c.Check(context.Background(), nil); err == nil {
			t.Errorf("base %q accepted for Check", base)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("a request was made")
	}
}

func TestLatestUnknownProduct(t *testing.T) {
	c, _, hits := serve(t, 200, "application/json", wanderFile)
	for _, p := range []string{"", "other", "../x", "Wander"} {
		if _, err := c.Latest(context.Background(), p); err == nil {
			t.Errorf("product %q accepted", p)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("a request was made")
	}
}

func TestCancelledContext(t *testing.T) {
	c, _, _ := serve(t, 200, "application/json", wanderFile)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Latest(ctx, "wander"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestCallerClientNotModified(t *testing.T) {
	c, _, _ := serve(t, 200, "application/json", wanderFile)
	hc := c.HTTPClient
	hc.Timeout = 0
	hc.CheckRedirect = nil
	if _, err := c.Latest(context.Background(), "wander"); err != nil {
		t.Fatal(err)
	}
	if hc.Timeout != 0 || hc.CheckRedirect != nil {
		t.Fatal("caller's client was modified")
	}
}

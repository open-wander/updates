package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/open-wander/updates/generator"
)

const sentinel = "test-token-sentinel"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "generator", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fakeAPI serves handlers keyed by request path and records requests.
type fakeAPI struct {
	srv  *httptest.Server
	mu   sync.Mutex
	auth []string
	reqs []string
}

func newAPI(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.reqs = append(f.reqs, r.URL.RequestURI())
		f.mu.Unlock()
		if r.Header.Get("Accept") != "application/vnd.github+json" || r.Header.Get("X-GitHub-Api-Version") == "" || r.Header.Get("User-Agent") != "open-wander-updates-generator" {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// fixtureHandler serves the saved fixtures; ramble has no advisories.
func fixtureHandler(t *testing.T, over map[string]func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
	// Read the fixtures here, on the test goroutine: t.Fatal must not run in
	// the server's handler goroutine.
	fx := map[string][]byte{}
	for _, name := range []string{"wander-releases.json", "wander-advisories.json", "ramble-releases.json"} {
		fx[name] = fixture(t, name)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if h, ok := over[r.URL.Path]; ok {
			h(w, r)
			return
		}
		switch r.URL.Path {
		case "/repos/open-wander/wander/releases":
			w.Write(fx["wander-releases.json"])
		case "/repos/open-wander/wander/security-advisories":
			w.Write(fx["wander-advisories.json"])
		case "/repos/open-wander/ramble/releases":
			w.Write(fx["ramble-releases.json"])
		case "/repos/open-wander/ramble/security-advisories":
			w.Write([]byte("[]"))
		default:
			http.NotFound(w, r)
		}
	}
}

func runCmd(t *testing.T, api *fakeAPI, token, out string, extra ...string) (int, string, string) {
	t.Helper()
	var so, se bytes.Buffer
	args := append([]string{"-out", out, "-api", api.srv.URL}, extra...)
	code := run(context.Background(), args, token, &so, &se)
	return code, so.String(), se.String()
}

func expected(t *testing.T, product string) []byte {
	t.Helper()
	rel, err := generator.DecodeReleases(fixture(t, product+"-releases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var adv []generator.RepoAdvisory
	if product == "wander" {
		adv, err = generator.DecodeAdvisories(fixture(t, "wander-advisories.json"))
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := generator.Build(product, rel, adv)
	if err != nil {
		t.Fatal(err)
	}
	b, err := generator.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func target(out, product string) string {
	return filepath.Join(out, "v1", product, "latest.json")
}

func TestWritesFixtureOutput(t *testing.T) {
	api := newAPI(t, fixtureHandler(t, nil))
	out := t.TempDir()
	code, so, se := runCmd(t, api, "", out)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, se)
	}
	for _, p := range []string{"wander", "ramble"} {
		got, err := os.ReadFile(target(out, p))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, expected(t, p)) {
			t.Errorf("%s: file differs from Marshal(Build(...))", p)
		}
		st, _ := os.Stat(target(out, p))
		if st.Mode().Perm() != 0o644 {
			t.Errorf("%s mode = %v", p, st.Mode().Perm())
		}
		dir, _ := os.Stat(filepath.Dir(target(out, p)))
		if dir.Mode().Perm() != 0o755 {
			t.Errorf("%s dir mode = %v", p, dir.Mode().Perm())
		}
		ents, _ := os.ReadDir(filepath.Dir(target(out, p)))
		if len(ents) != 1 {
			t.Errorf("%s: leftover files in output directory", p)
		}
	}
	lines := strings.Split(strings.TrimSpace(so), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "ramble latest=") || !strings.HasPrefix(lines[1], "wander latest=") ||
		!strings.Contains(lines[1], "changed=true") || !strings.Contains(lines[1], "advisories=") {
		t.Errorf("stdout = %q", so)
	}
}

func TestProductFlag(t *testing.T) {
	api := newAPI(t, fixtureHandler(t, nil))
	out := t.TempDir()
	if code, _, se := runCmd(t, api, "", out, "-product", "ramble"); code != 0 {
		t.Fatalf("exit %d: %s", code, se)
	}
	if _, err := os.Stat(target(out, "wander")); err == nil {
		t.Error("wander written although not requested")
	}
	if _, err := os.Stat(target(out, "ramble")); err != nil {
		t.Error(err)
	}
}

func TestUnknownProductIsUsageError(t *testing.T) {
	api := newAPI(t, fixtureHandler(t, nil))
	code, _, se := runCmd(t, api, "", t.TempDir(), "-product", "wander,nope")
	if code != 2 {
		t.Errorf("exit = %d", code)
	}
	if len(api.reqs) != 0 {
		t.Error("fetched before rejecting the product")
	}
	if !strings.Contains(se, "nope") {
		t.Errorf("stderr = %q", se)
	}
}

func TestFailureLeavesFileAndContinues(t *testing.T) {
	// Both synthetic advisories start from a valid fixture entry so that the
	// only problem Build sees is the one under test.
	mutate := func(f func(a map[string]any)) []byte {
		var advs []map[string]any
		if err := json.Unmarshal(fixture(t, "wander-advisories.json"), &advs); err != nil {
			t.Fatal(err)
		}
		f(advs[0])
		b, err := json.Marshal(advs)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	badRange := mutate(func(a map[string]any) {
		a["vulnerabilities"].([]any)[0].(map[string]any)["vulnerable_version_range"] = ">= 0.1.0, < 0.2.0, > 0.3.0"
	})
	marker := mutate(func(a map[string]any) { a["description"] = "Components: nonsense" })
	tests := []struct {
		name string
		over func(http.ResponseWriter, *http.Request)
		want string
	}{
		{"server error", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "secret body "+sentinel, 500)
		}, "status 500"},
		{"unsupported range", func(w http.ResponseWriter, r *http.Request) { w.Write(badRange) }, "unsupported form"},
		{"components marker", func(w http.ResponseWriter, r *http.Request) { w.Write(marker) }, "invalid Components marker"},
		{"not json", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) }, "wander"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := newAPI(t, fixtureHandler(t, map[string]func(http.ResponseWriter, *http.Request){
				"/repos/open-wander/wander/security-advisories": tc.over,
			}))
			out := t.TempDir()
			old := []byte("last good\n")
			if err := os.MkdirAll(filepath.Dir(target(out, "wander")), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target(out, "wander"), old, 0o644); err != nil {
				t.Fatal(err)
			}
			code, so, se := runCmd(t, api, sentinel, out)
			if code == 0 {
				t.Error("exit 0 despite failure")
			}
			got, _ := os.ReadFile(target(out, "wander"))
			if !bytes.Equal(got, old) {
				t.Errorf("wander file changed: %q", got)
			}
			ramble, err := os.ReadFile(target(out, "ramble"))
			if err != nil || !bytes.Equal(ramble, expected(t, "ramble")) {
				t.Errorf("ramble not written: %v", err)
			}
			if !strings.Contains(so, "wander FAILED") {
				t.Errorf("stdout = %q", so)
			}
			if !strings.Contains(se, tc.want) {
				t.Errorf("stderr does not name the cause %q: %q", tc.want, se)
			}
			for _, s := range []string{so, se} {
				if strings.Contains(s, sentinel) || strings.Contains(s, "secret body") || strings.Contains(s, "<html>") {
					t.Errorf("leak in output %q", s)
				}
			}
		})
	}
}

func TestFailureWithNoExistingFileWritesNothing(t *testing.T) {
	api := newAPI(t, fixtureHandler(t, map[string]func(http.ResponseWriter, *http.Request){
		"/repos/open-wander/wander/releases": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 502) },
	}))
	out := t.TempDir()
	if code, _, _ := runCmd(t, api, "", out); code != 1 {
		t.Errorf("exit = %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "v1", "wander")); err == nil {
		t.Error("directory created for failed product")
	}
}

func TestUnchangedFileNotRewritten(t *testing.T) {
	api := newAPI(t, fixtureHandler(t, nil))
	out := t.TempDir()
	if code, _, se := runCmd(t, api, "", out); code != 0 {
		t.Fatal(se)
	}
	past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, p := range []string{"wander", "ramble"} {
		if err := os.Chtimes(target(out, p), past, past); err != nil {
			t.Fatal(err)
		}
	}
	code, so, se := runCmd(t, api, "", out)
	if code != 0 {
		t.Fatal(se)
	}
	for _, p := range []string{"wander", "ramble"} {
		st, _ := os.Stat(target(out, p))
		if !st.ModTime().Equal(past) {
			t.Errorf("%s rewritten: mtime %v", p, st.ModTime())
		}
	}
	if strings.Count(so, "changed=false") != 2 {
		t.Errorf("stdout = %q", so)
	}
}

func TestToken(t *testing.T) {
	tests := []struct {
		name, token, want string
	}{
		{"set", sentinel, "Bearer " + sentinel},
		{"empty", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := newAPI(t, fixtureHandler(t, nil))
			code, so, se := runCmd(t, api, tc.token, t.TempDir())
			if code != 0 {
				t.Fatal(se)
			}
			if len(api.auth) == 0 {
				t.Fatal("no requests")
			}
			for _, a := range api.auth {
				if a != tc.want {
					t.Errorf("Authorization = %q, want %q", a, tc.want)
				}
			}
			if strings.Contains(so+se, sentinel) {
				t.Error("token in output")
			}
		})
	}
}

func TestTokenNeedsTLS(t *testing.T) {
	for _, tc := range []struct {
		base, token string
		ok          bool
	}{
		{"https://api.github.com", "x", true},
		{"http://127.0.0.1:1", "x", true},
		{"http://localhost:1", "x", true},
		{"http://example.org", "", true},
		{"http://example.org", "x", false},
	} {
		_, err := newClient(tc.base, tc.token)
		if (err == nil) != tc.ok {
			t.Errorf("newClient(%q, token=%v) err = %v", tc.base, tc.token != "", err)
		}
	}
}

func TestPagination(t *testing.T) {
	rel := fixture(t, "wander-releases.json")
	adv := fixture(t, "wander-advisories.json")
	var relRaw, advRaw []any
	if err := json.Unmarshal(rel, &relRaw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(adv, &advRaw); err != nil {
		t.Fatal(err)
	}
	if len(relRaw) < 2 || len(advRaw) < 2 {
		t.Fatal("fixtures too small to split")
	}
	split := func(items []any) [2][]byte {
		h := len(items) / 2
		a, _ := json.Marshal(items[:h])
		b, _ := json.Marshal(items[h:])
		return [2][]byte{a, b}
	}
	rp, ap := split(relRaw), split(advRaw)
	paged := func(pages [2][]byte, path string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("per_page") != "100" {
				http.Error(w, "per_page", 400)
				return
			}
			if r.URL.Path == "/repos/open-wander/wander/security-advisories" && r.URL.Query().Get("state") != "published" {
				http.Error(w, "state", 400)
				return
			}
			if r.URL.Query().Get("page") == "2" {
				w.Write(pages[1])
				return
			}
			next := fmt.Sprintf("<http://%s%s?per_page=100&page=2&state=published>; rel=\"next\", <http://%s%s?page=9>; rel=\"last\"", r.Host, path, r.Host, path)
			w.Header().Set("Link", next)
			w.Write(pages[0])
		}
	}
	api := newAPI(t, fixtureHandler(t, map[string]func(http.ResponseWriter, *http.Request){
		"/repos/open-wander/wander/releases":            paged(rp, "/repos/open-wander/wander/releases"),
		"/repos/open-wander/wander/security-advisories": paged(ap, "/repos/open-wander/wander/security-advisories"),
	}))
	out := t.TempDir()
	if code, _, se := runCmd(t, api, "", out, "-product", "wander"); code != 0 {
		t.Fatal(se)
	}
	got, _ := os.ReadFile(target(out, "wander"))
	if !bytes.Equal(got, expected(t, "wander")) {
		t.Error("paginated output differs from unpaginated")
	}
}

func TestPageCapIsAnError(t *testing.T) {
	api := newAPI(t, fixtureHandler(t, map[string]func(http.ResponseWriter, *http.Request){
		"/repos/open-wander/wander/security-advisories": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Link", fmt.Sprintf("<http://%s%s?page=2>; rel=\"next\"", r.Host, r.URL.Path))
			w.Write([]byte("[]"))
		},
	}))
	out := t.TempDir()
	code, _, se := runCmd(t, api, "", out, "-product", "wander")
	if code != 1 || !strings.Contains(se, "pages") {
		t.Errorf("exit %d stderr %q", code, se)
	}
	if _, err := os.Stat(target(out, "wander")); err == nil {
		t.Error("file written after truncation")
	}
}

func TestOffHostNextLinkRefused(t *testing.T) {
	other := newAPI(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("[]")) })
	api := newAPI(t, fixtureHandler(t, map[string]func(http.ResponseWriter, *http.Request){
		"/repos/open-wander/wander/security-advisories": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Link", fmt.Sprintf("<%s/steal>; rel=\"next\"", other.srv.URL))
			w.Write([]byte("[]"))
		},
	}))
	code, _, se := runCmd(t, api, sentinel, t.TempDir(), "-product", "wander")
	if code != 1 {
		t.Errorf("exit = %d", code)
	}
	if len(other.reqs) != 0 {
		t.Error("request reached the other host")
	}
	if strings.Contains(se, sentinel) {
		t.Error("token in stderr")
	}
}

func TestRedirectRefused(t *testing.T) {
	other := newAPI(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("[]")) })
	api := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.srv.URL+"/x", http.StatusFound)
	})
	code, _, _ := runCmd(t, api, sentinel, t.TempDir(), "-product", "ramble")
	if code != 1 || len(other.reqs) != 0 {
		t.Errorf("exit %d, other host hit %d times", code, len(other.reqs))
	}
}

func TestOversizeBody(t *testing.T) {
	api := newAPI(t, fixtureHandler(t, map[string]func(http.ResponseWriter, *http.Request){
		"/repos/open-wander/ramble/releases": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("["))
			w.Write(bytes.Repeat([]byte(" "), maxBody+1))
			w.Write([]byte("]"))
		},
	}))
	out := t.TempDir()
	code, _, se := runCmd(t, api, "", out, "-product", "ramble")
	if code != 1 || !strings.Contains(se, "too large") {
		t.Errorf("exit %d stderr %q", code, se)
	}
	if _, err := os.Stat(target(out, "ramble")); err == nil {
		t.Error("file written")
	}
}

func TestStatusErrorNamesEndpointOnly(t *testing.T) {
	api := newAPI(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "body-text", 500) })
	_, _, se := runCmd(t, api, sentinel, t.TempDir(), "-product", "ramble")
	if !strings.Contains(se, "GET /repos/open-wander/ramble/releases: status 500") {
		t.Errorf("stderr = %q", se)
	}
	if strings.Contains(se, "body-text") || strings.Contains(se, "127.0.0.1") {
		t.Errorf("stderr leaks detail: %q", se)
	}
}

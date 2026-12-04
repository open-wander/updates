package service

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/open-wander/updates/productfile"
)

const (
	idA = "a1b2c3d4e5f60718293a4b5c6d7e8f90"
	idB = "f0e1d2c3b4a5968778695a4b3c2d1e0f"
)

func TestCheckValid(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []Check // empty means answered but not counted
	}{
		{"server with both ids", `{"version":"1.2.3","os":"linux","arch":"amd64","role":"server","instance_id":"` + idA + `","cluster_id":"` + idB + `"}`,
			[]Check{{Day: "2026-03-04", Product: "wander", Version: "1.2.3", OS: "linux", Arch: "amd64", Role: "server", InstanceID: idA, ClusterID: idB}}},
		{"server with instance only", `{"version":"1.2.3","os":"darwin","arch":"arm64","role":"server","instance_id":"` + idA + `"}`,
			[]Check{{Day: "2026-03-04", Product: "wander", Version: "1.2.3", OS: "darwin", Arch: "arm64", Role: "server", InstanceID: idA}}},
		{"server with cluster only", `{"version":"1.2.3","os":"linux","arch":"amd64","role":"server","cluster_id":"` + idB + `"}`,
			[]Check{{Day: "2026-03-04", Product: "wander", Version: "1.2.3", OS: "linux", Arch: "amd64", Role: "server", ClusterID: idB}}},
		{"server without ids is not counted", `{"version":"1.2.3","os":"linux","arch":"amd64","role":"server"}`, nil},
		{"client with instance", `{"version":"1.2.3","os":"windows","arch":"arm","role":"client","instance_id":"` + idA + `"}`,
			[]Check{{Day: "2026-03-04", Product: "wander", Version: "1.2.3", OS: "windows", Arch: "arm", Role: "client", InstanceID: idA}}},
		{"client without ids is not counted", `{"version":"1.2.3","os":"freebsd","arch":"other","role":"client"}`, nil},
		{"leading v removed", `{"version":"v1.2.3-rc.1","os":"other","arch":"amd64","role":"client","instance_id":"` + idA + `"}`,
			[]Check{{Day: "2026-03-04", Product: "wander", Version: "1.2.3-rc.1", OS: "other", Arch: "amd64", Role: "client", InstanceID: idA}}},
		{"member order is free", `{"role":"client","arch":"amd64","os":"linux","instance_id":"` + idA + `","version":"0.0.1"}`,
			[]Check{{Day: "2026-03-04", Product: "wander", Version: "0.0.1", OS: "linux", Arch: "amd64", Role: "client", InstanceID: idA}}},
		{"64 character version", `{"version":"1.0.0-` + strings.Repeat("a", 58) + `","os":"linux","arch":"amd64","role":"client","instance_id":"` + idA + `"}`,
			[]Check{{Day: "2026-03-04", Product: "wander", Version: "1.0.0-" + strings.Repeat("a", 58), OS: "linux", Arch: "amd64", Role: "client", InstanceID: idA}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newCheckRig(t)
			rec := postCheck(r.h, "application/json", tc.body)
			if rec.Code != 200 {
				t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
			}
			if rec.Body.String() != wanderJSON {
				t.Errorf("body %q", rec.Body.String())
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("content type %q", got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("cache control %q", got)
			}
			got := r.counter.all()
			if len(got) != len(tc.want) {
				t.Fatalf("counted %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("check %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestCheckAllowlists(t *testing.T) {
	field := func(name, val string) string {
		m := map[string]string{"version": "1.0.0", "os": "linux", "arch": "amd64", "role": "client"}
		m[name] = val
		return `{"version":"` + m["version"] + `","os":"` + m["os"] + `","arch":"` + m["arch"] + `","role":"` + m["role"] + `","instance_id":"` + idA + `"}`
	}
	for name, vals := range map[string][]string{
		"os":   {"linux", "darwin", "windows", "freebsd", "other"},
		"arch": {"amd64", "arm64", "arm", "other"},
		"role": {"server", "client"},
	} {
		for _, v := range vals {
			if rec := postCheck(newCheckRig(t).h, "application/json", field(name, v)); rec.Code != 200 {
				t.Errorf("%s=%s: status %d", name, v, rec.Code)
			}
		}
		for _, v := range []string{"", "Linux", "plan9", "386", "x86_64", "admin", "linux "} {
			r := newCheckRig(t)
			if rec := postCheck(r.h, "application/json", field(name, v)); rec.Code != 400 {
				t.Errorf("%s=%q: status %d", name, v, rec.Code)
			}
			if len(r.counter.all()) != 0 {
				t.Errorf("%s=%q was counted", name, v)
			}
		}
	}
}

func TestCheckInvalid(t *testing.T) {
	base := func(extra string) string {
		return `{"version":"1.0.0","os":"linux","arch":"amd64","role":"server"` + extra + `}`
	}
	tests := []struct {
		name, ct, body string
		status         int
	}{
		{"unknown field", "application/json", base(`,"extra":"x"`), 400},
		{"missing version", "application/json", `{"os":"linux","arch":"amd64","role":"server"}`, 400},
		{"missing os", "application/json", `{"version":"1.0.0","arch":"amd64","role":"server"}`, 400},
		{"missing arch", "application/json", `{"version":"1.0.0","os":"linux","role":"server"}`, 400},
		{"missing role", "application/json", `{"version":"1.0.0","os":"linux","arch":"amd64"}`, 400},
		{"null optional", "application/json", base(`,"instance_id":null`), 400},
		{"null required", "application/json", `{"version":null,"os":"linux","arch":"amd64","role":"server"}`, 400},
		{"null body", "application/json", `null`, 400},
		{"duplicate key", "application/json", base(`,"os":"darwin"`), 400},
		{"case variant name", "application/json", `{"Version":"1.0.0","os":"linux","arch":"amd64","role":"server"}`, 400},
		{"case variant extra", "application/json", base(`,"Instance_ID":"` + idA + `"`), 400},
		{"trailing data", "application/json", base("") + ` {}`, 400},
		{"trailing garbage", "application/json", base("") + `x`, 400},
		{"empty body", "application/json", ``, 400},
		{"not an object", "application/json", `[]`, 400},
		{"wrong type", "application/json", `{"version":1,"os":"linux","arch":"amd64","role":"server"}`, 400},
		{"empty instance_id", "application/json", base(`,"instance_id":""`), 400},
		{"empty cluster_id", "application/json", base(`,"cluster_id":""`), 400},
		{"uppercase hex", "application/json", base(`,"instance_id":"` + strings.ToUpper(idA) + `"`), 400},
		{"non hex", "application/json", base(`,"instance_id":"` + strings.Repeat("g", 32) + `"`), 400},
		{"31 chars", "application/json", base(`,"instance_id":"` + idA[:31] + `"`), 400},
		{"33 chars", "application/json", base(`,"instance_id":"` + idA + `0"`), 400},
		{"cluster 31 chars", "application/json", base(`,"cluster_id":"` + idB[:31] + `"`), 400},
		{"cluster 33 chars", "application/json", base(`,"cluster_id":"` + idB + `0"`), 400},
		{"cluster uppercase", "application/json", base(`,"cluster_id":"` + strings.ToUpper(idB) + `"`), 400},
		{"cluster with client", "application/json", `{"version":"1.0.0","os":"linux","arch":"amd64","role":"client","cluster_id":"` + idB + `"}`, 400},
		{"65 char version", "application/json", `{"version":"1.0.0-` + strings.Repeat("a", 59) + `","os":"linux","arch":"amd64","role":"server"}`, 400},
		{"65 char with v", "application/json", `{"version":"v1.0.0-` + strings.Repeat("a", 59) + `","os":"linux","arch":"amd64","role":"server"}`, 400},
		{"build metadata", "application/json", `{"version":"1.0.0+build","os":"linux","arch":"amd64","role":"server"}`, 400},
		{"two leading v", "application/json", `{"version":"vv1.0.0","os":"linux","arch":"amd64","role":"server"}`, 400},
		{"uppercase V", "application/json", `{"version":"V1.0.0","os":"linux","arch":"amd64","role":"server"}`, 400},
		{"not semver", "application/json", `{"version":"1.0","os":"linux","arch":"amd64","role":"server"}`, 400},
		{"1 KiB plus one", "application/json", base("") + strings.Repeat(" ", 1025-len(base(""))), 413},
		{"no content type", "", base(""), 415},
		{"text/plain", "text/plain", base(""), 415},
		{"form", "application/x-www-form-urlencoded", base(""), 415},
		{"json subtype", "application/jsonx", base(""), 415},
		{"bad media type", "application/json;;", base(""), 415},
		{"other charset", "application/json; charset=latin1", base(""), 415},
		{"other parameter", "application/json; boundary=x", base(""), 415},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newCheckRig(t)
			rec := postCheck(r.h, tc.ct, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d", rec.Code, tc.status)
			}
			want := map[int]string{400: "bad request\n", 413: "request too large\n", 415: "unsupported media type\n"}[tc.status]
			if got := rec.Body.String(); got != want {
				t.Errorf("body %q, want %q", got, want)
			}
			if len(r.counter.all()) != 0 {
				t.Error("invalid check was counted")
			}
			if got := r.logs.String(); got != "" {
				t.Errorf("invalid check logged: %s", got)
			}
		})
	}
}

func TestCheckContentTypeVariants(t *testing.T) {
	body := `{"version":"1.0.0","os":"linux","arch":"amd64","role":"client","instance_id":"` + idA + `"}`
	for _, ct := range []string{"application/json", "application/json; charset=utf-8", "Application/JSON; charset=UTF-8"} {
		if rec := postCheck(newCheckRig(t).h, ct, body); rec.Code != 200 {
			t.Errorf("%q: status %d", ct, rec.Code)
		}
	}
}

func TestCheckBodySizeBoundary(t *testing.T) {
	body := `{"version":"1.0.0","os":"linux","arch":"amd64","role":"client","instance_id":"` + idA + `"}`
	padded := body + strings.Repeat(" ", 1024-len(body))
	if rec := postCheck(newCheckRig(t).h, "application/json", padded); rec.Code != 200 {
		t.Errorf("1024 bytes: status %d", rec.Code)
	}
	if rec := postCheck(newCheckRig(t).h, "application/json", padded+" "); rec.Code != 413 {
		t.Errorf("1025 bytes: status %d", rec.Code)
	}
}

func TestCheckMethods(t *testing.T) {
	h := newCheckRig(t).h
	for _, m := range []string{"GET", "HEAD", "PUT", "DELETE"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(m, "/v1/check", nil))
		if rec.Code != 405 || rec.Header().Get("Allow") == "" || !strings.Contains(rec.Header().Get("Allow"), "POST") {
			t.Errorf("%s: status %d allow %q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/wander/latest.json", nil))
	if rec.Code != 405 || rec.Header().Get("Allow") == "" {
		t.Errorf("POST on latest: status %d allow %q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestCheckReplyMatchesGet(t *testing.T) {
	r := newCheckRig(t)
	get := serve(t, r.h, "GET", "/v1/wander/latest.json")
	post := postCheck(r.h, "application/json", `{"version":"1.0.0","os":"linux","arch":"amd64","role":"client"}`)
	if post.Code != 200 || !bytes.Equal(get.Body.Bytes(), post.Body.Bytes()) {
		t.Fatalf("post %d %q, get %q", post.Code, post.Body.String(), get.Body.String())
	}
	if post.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff missing")
	}
}

func TestCheckCountFailureStillAnswers(t *testing.T) {
	r := newCheckRig(t)
	r.counter.err = errors.New("boom " + idA)
	rec := postCheck(r.h, "application/json", `{"version":"1.0.0","os":"linux","arch":"amd64","role":"client","instance_id":"`+idA+`"}`)
	if rec.Code != 200 || rec.Body.String() != wanderJSON {
		t.Fatalf("status %d", rec.Code)
	}
	if n := strings.Count(r.logs.String(), "\n"); n != 1 {
		t.Fatalf("log lines %d: %s", n, r.logs.String())
	}
	if strings.Contains(r.logs.String(), idA) || strings.Contains(r.logs.String(), "boom") {
		t.Errorf("log leaks error text: %s", r.logs.String())
	}
}

func TestCountErrorClass(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.Canceled, "canceled"},
		{context.DeadlineExceeded, "timeout"},
		{errors.Join(errors.New("x"), context.Canceled), "canceled"},
		{errors.New("secret"), "store"},
	} {
		if got := countErrorClass(tc.err); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestCheckLogsNeverContainRequestData(t *testing.T) {
	const ver = "7.7.7-zqxleak"
	for _, tc := range []struct{ name, product, path, role, cluster string }{
		{"legacy route", "wander", "/v1/check", "server", `,"cluster_id":"` + idB + `"`},
		{"wander route", "wander", "/v1/wander/check", "server", `,"cluster_id":"` + idB + `"`},
		{"ramble route", "ramble", "/v1/ramble/check", "cli", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newCheckRig(t)
			r.srv.caps[tc.product].maxRequests = 1
			body := func(v, inst string) string {
				return `{"version":"` + v + `","os":"linux","arch":"amd64","role":"` + tc.role + `","instance_id":"` + inst + `"` + tc.cluster + `}`
			}
			post := func(ct, b string) { postCheckTo(r.h, tc.path, ct, b) }
			post("application/json", body(ver, idA))                  // valid
			post("application/json", body("v"+ver, idA))              // over cap
			post("application/json", body(ver, strings.ToUpper(idA))) // invalid
			post("application/json", body(ver+"+x", idA))             // invalid
			post("text/plain", body(ver, idA))                        // invalid
			r.counter.err = errors.New(ver + idA + idB)
			r.srv.caps[tc.product].maxRequests = 1_000_000
			post("application/json", body(ver, idA)) // failure
			out := r.logs.String()
			if out == "" {
				t.Fatal("expected cap and failure log lines")
			}
			for _, s := range []string{ver, "zqxleak", idA, idB, strings.ToUpper(idA), strings.ToUpper(idB), "v" + ver} {
				if strings.Contains(out, s) {
					t.Errorf("log contains %q: %s", s, out)
				}
			}
		})
	}
}

func checkBody(role, extra string) string {
	return `{"version":"1.0.0","os":"linux","arch":"amd64","role":"` + role + `"` + extra + `}`
}

func TestRambleCheckValid(t *testing.T) {
	tests := []struct {
		name, body string
		want       []Check
	}{
		{"cli with instance", checkBody("cli", `,"instance_id":"`+idA+`"`),
			[]Check{{Day: "2026-03-04", Product: "ramble", Version: "1.0.0", OS: "linux", Arch: "amd64", Role: "cli", InstanceID: idA}}},
		{"server with instance", checkBody("server", `,"instance_id":"`+idA+`"`),
			[]Check{{Day: "2026-03-04", Product: "ramble", Version: "1.0.0", OS: "linux", Arch: "amd64", Role: "server", InstanceID: idA}}},
		{"cli without id is not counted", checkBody("cli", ""), nil},
		{"server without id is not counted", checkBody("server", ""), nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newCheckRig(t)
			rec := postCheckTo(r.h, "/v1/ramble/check", "application/json", tc.body)
			if rec.Code != 200 || rec.Body.String() != rambleJSON {
				t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("cache control %q", got)
			}
			got := r.counter.all()
			if len(got) != len(tc.want) {
				t.Fatalf("counted %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] || got[i].ClusterID != "" {
					t.Errorf("check %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestRambleCheckInvalid(t *testing.T) {
	inst := `,"instance_id":"` + idA + `"`
	tests := []struct{ name, path, body string }{
		{"client role", "/v1/ramble/check", checkBody("client", inst)},
		{"cluster with server", "/v1/ramble/check", checkBody("server", `,"cluster_id":"`+idB+`"`)},
		{"cluster with cli", "/v1/ramble/check", checkBody("cli", `,"cluster_id":"`+idB+`"`)},
		{"cluster with both ids", "/v1/ramble/check", checkBody("server", inst+`,"cluster_id":"`+idB+`"`)},
		{"invalid cluster", "/v1/ramble/check", checkBody("server", `,"cluster_id":"zz"`)},
		{"empty cluster", "/v1/ramble/check", checkBody("cli", `,"cluster_id":""`)},
		{"unknown member product", "/v1/ramble/check", checkBody("cli", `,"product":"ramble"`)},
		{"unknown member cluster", "/v1/ramble/check", checkBody("cli", `,"cluster":"x"`)},
		{"unknown member", "/v1/ramble/check", checkBody("cli", `,"extra":1`)},
		{"uppercase id", "/v1/ramble/check", checkBody("cli", `,"instance_id":"`+strings.ToUpper(idA)+`"`)},
		{"short id", "/v1/ramble/check", checkBody("cli", `,"instance_id":"`+idA[:31]+`"`)},
		{"bad id", "/v1/ramble/check", checkBody("cli", `,"instance_id":"nope"`)},
		{"null id", "/v1/ramble/check", checkBody("cli", `,"instance_id":null`)},
		{"null body", "/v1/ramble/check", `null`},
		{"wander cli on legacy route", "/v1/check", checkBody("cli", inst)},
		{"wander cli on wander route", "/v1/wander/check", checkBody("cli", inst)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newCheckRig(t)
			rec := postCheckTo(r.h, tc.path, "application/json", tc.body)
			if rec.Code != 400 || rec.Body.String() != "bad request\n" {
				t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
			}
			if len(r.counter.all()) != 0 || r.logs.String() != "" {
				t.Error("refusal counted or logged")
			}
		})
	}
}

// The two Wander routes must run the same code, so every outcome is compared.
func TestCheckAliasParity(t *testing.T) {
	tests := []struct{ name, ct, body string }{
		{"server both ids", "application/json", checkBody("server", `,"instance_id":"`+idA+`","cluster_id":"`+idB+`"`)},
		{"server cluster only", "application/json", checkBody("server", `,"cluster_id":"`+idB+`"`)},
		{"client instance", "application/json", checkBody("client", `,"instance_id":"`+idA+`"`)},
		{"client no id", "application/json", checkBody("client", "")},
		{"client cluster", "application/json", checkBody("client", `,"cluster_id":"`+idB+`"`)},
		{"cli role", "application/json", checkBody("cli", "")},
		{"unknown member", "application/json", checkBody("client", `,"x":1`)},
		{"null", "application/json", `null`},
		{"bad type", "text/plain", checkBody("client", "")},
		{"no type", "", checkBody("client", "")},
		{"oversize", "application/json", checkBody("client", "") + strings.Repeat(" ", 1100)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, b := newCheckRig(t), newCheckRig(t)
			ra := postCheckTo(a.h, "/v1/check", tc.ct, tc.body)
			rb := postCheckTo(b.h, "/v1/wander/check", tc.ct, tc.body)
			if ra.Code != rb.Code || !bytes.Equal(ra.Body.Bytes(), rb.Body.Bytes()) {
				t.Fatalf("legacy %d %q, alias %d %q", ra.Code, ra.Body.String(), rb.Code, rb.Body.String())
			}
			for _, h := range []string{"Content-Type", "Cache-Control"} {
				if ra.Header().Get(h) != rb.Header().Get(h) {
					t.Errorf("%s differs: %q vs %q", h, ra.Header().Get(h), rb.Header().Get(h))
				}
			}
			ca, cb := a.counter.all(), b.counter.all()
			if len(ca) != len(cb) {
				t.Fatalf("counted %v vs %v", ca, cb)
			}
			for i := range ca {
				if ca[i] != cb[i] || ca[i].Product != "wander" {
					t.Errorf("check %d: %+v vs %+v", i, ca[i], cb[i])
				}
			}
		})
	}
	// Parity must not be vacuous: a cluster id is still kept on both routes.
	for _, path := range []string{"/v1/check", "/v1/wander/check"} {
		r := newCheckRig(t)
		postCheckTo(r.h, path, "application/json", checkBody("server", `,"cluster_id":"`+idB+`"`))
		if got := r.counter.all(); len(got) != 1 || got[0].ClusterID != idB {
			t.Fatalf("%s: got %+v", path, got)
		}
	}
}

func TestRambleCheckReplyMatchesGet(t *testing.T) {
	r := newCheckRig(t)
	get := serve(t, r.h, "GET", "/v1/ramble/latest.json")
	post := postCheckTo(r.h, "/v1/ramble/check", "application/json", checkBody("cli", ""))
	if post.Code != 200 || !bytes.Equal(get.Body.Bytes(), post.Body.Bytes()) {
		t.Fatalf("post %d %q, get %q", post.Code, post.Body.String(), get.Body.String())
	}
	if post.Header().Get("Cache-Control") != "no-store" || post.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("headers wrong")
	}
}

func TestCapsArePerProduct(t *testing.T) {
	inst := `,"instance_id":"` + idA + `"`
	count := func(r *checkRig) (wander, ramble int) {
		for _, c := range r.counter.all() {
			switch c.Product {
			case "wander":
				wander++
			case "ramble":
				ramble++
			}
		}
		return wander, ramble
	}

	t.Run("requests", func(t *testing.T) {
		r := newCheckRig(t)
		r.srv.caps["wander"].maxRequests = 1
		for range 3 {
			postCheck(r.h, "application/json", checkBody("client", inst))
		}
		for range 2 {
			postCheckTo(r.h, "/v1/ramble/check", "application/json", checkBody("cli", inst))
		}
		if w, rm := count(r); w != 1 || rm != 2 {
			t.Fatalf("wander %d, ramble %d", w, rm)
		}
		logs := r.logs.String()
		if strings.Count(logs, "\n") != 1 || !strings.Contains(logs, `"product":"wander"`) {
			t.Errorf("logs: %s", logs)
		}
	})

	t.Run("versions", func(t *testing.T) {
		r := newCheckRig(t)
		r.srv.caps["ramble"].maxVersions = 1
		for _, v := range []string{"1.0.0", "1.0.1"} {
			body := func(role string) string {
				return `{"version":"` + v + `","os":"linux","arch":"amd64","role":"` + role + `"` + inst + `}`
			}
			postCheckTo(r.h, "/v1/ramble/check", "application/json", body("cli"))
			postCheck(r.h, "application/json", body("client"))
		}
		if w, rm := count(r); w != 2 || rm != 1 {
			t.Fatalf("wander %d, ramble %d", w, rm)
		}
		if !strings.Contains(r.logs.String(), `"product":"ramble"`) {
			t.Errorf("logs: %s", r.logs.String())
		}
	})
}

func TestEveryProductHasCaps(t *testing.T) {
	s := NewServer(&Store{}, NopCounter{}, discardLogger())
	for _, p := range productfile.Products() {
		if s.caps[p] == nil {
			t.Errorf("no caps for %q", p)
		}
	}
}

func TestClusterRoleTableMatchesProducts(t *testing.T) {
	for product, role := range clusterRole {
		if !slices.Contains(productfile.Components[product], role) {
			t.Errorf("clusterRole %q:%q not in productfile.Components", product, role)
		}
	}
}

func TestCheckDayIsUTC(t *testing.T) {
	r := newCheckRig(t)
	plus2 := time.FixedZone("x", 2*3600)
	r.clock.set(time.Date(2026, 3, 5, 1, 30, 0, 0, plus2)) // 23:30 UTC on the 4th
	postCheck(r.h, "application/json", `{"version":"1.0.0","os":"linux","arch":"amd64","role":"client","instance_id":"`+idA+`"}`)
	if got := r.counter.all(); len(got) != 1 || got[0].Day != "2026-03-04" {
		t.Fatalf("got %+v", got)
	}
}

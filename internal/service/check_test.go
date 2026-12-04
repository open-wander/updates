package service

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
	r := newCheckRig(t)
	r.srv.caps.maxRequests = 1
	body := func(v, inst, cl string) string {
		return `{"version":"` + v + `","os":"linux","arch":"amd64","role":"server","instance_id":"` + inst + `","cluster_id":"` + cl + `"}`
	}
	postCheck(r.h, "application/json", body(ver, idA, idB))                  // valid
	postCheck(r.h, "application/json", body("v"+ver, idA, idB))              // over cap
	postCheck(r.h, "application/json", body(ver, strings.ToUpper(idA), idB)) // invalid
	postCheck(r.h, "application/json", body(ver+"+x", idA, idB))             // invalid
	postCheck(r.h, "text/plain", body(ver, idA, idB))                        // invalid
	r.counter.err = errors.New(ver + idA + idB)
	r.srv.caps.maxRequests = 1_000_000
	postCheck(r.h, "application/json", body(ver, idA, idB)) // failure
	out := r.logs.String()
	if out == "" {
		t.Fatal("expected cap and failure log lines")
	}
	for _, s := range []string{ver, "zqxleak", idA, idB, strings.ToUpper(idA), strings.ToUpper(idB), "v" + ver} {
		if strings.Contains(out, s) {
			t.Errorf("log contains %q: %s", s, out)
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

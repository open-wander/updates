package service

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDailyCapsDefaults(t *testing.T) {
	c := newDailyCaps()
	if c.maxVersions != 256 || c.maxRequests != 1_000_000 {
		t.Fatalf("limits %d %d", c.maxVersions, c.maxRequests)
	}
}

func TestDailyCapsAdmit(t *testing.T) {
	c := newDailyCaps()
	c.maxVersions, c.maxRequests = 2, 5

	for _, v := range []string{"1", "2", "1", "2"} {
		if ok, _, _ := c.admit("d1", v); !ok {
			t.Fatalf("version %s refused", v)
		}
	}
	ok, hit, first := c.admit("d1", "3")
	if ok || hit != capVersions || !first {
		t.Fatalf("got %v %q %v", ok, hit, first)
	}
	if ok, hit, first := c.admit("d1", "4"); ok || hit != capVersions || first {
		t.Fatalf("second hit: %v %q %v", ok, hit, first)
	}
	// A known version still passes the version cap.
	if ok, _, _ := c.admit("d1", "1"); !ok {
		t.Fatal("known version refused")
	}
	// Request cap (5) now reached.
	ok, hit, first = c.admit("d1", "1")
	if ok || hit != capRequests || !first {
		t.Fatalf("got %v %q %v", ok, hit, first)
	}
	if ok, _, first := c.admit("d1", "2"); ok || first {
		t.Fatal("request cap must log once")
	}
	// Next day resets everything, including the logged flags.
	if ok, _, _ := c.admit("d2", "9"); !ok {
		t.Fatal("new day refused")
	}
	c.admit("d2", "8")
	if ok, hit, first := c.admit("d2", "7"); ok || hit != capVersions || !first {
		t.Fatalf("after reset: %v %q %v", ok, hit, first)
	}
}

func TestDailyCapsConcurrent(t *testing.T) {
	c := newDailyCaps()
	c.maxRequests = 10
	var mu sync.Mutex
	admitted, firsts := 0, 0
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			ok, _, first := c.admit("d", strconv.Itoa(i))
			mu.Lock()
			defer mu.Unlock()
			if ok {
				admitted++
			}
			if first {
				firsts++
			}
		})
	}
	wg.Wait()
	if admitted != 10 || firsts != 1 {
		t.Fatalf("admitted %d firsts %d", admitted, firsts)
	}
}

func capBody(version string) string {
	return `{"version":"` + version + `","os":"linux","arch":"amd64","role":"client","instance_id":"` + idA + `"}`
}

func capLines(logs string) int { return strings.Count(logs, "daily cap reached") }

func TestCheckRequestCapLogsOncePerDayAndResets(t *testing.T) {
	r := newCheckRig(t)
	r.srv.caps["wander"].maxRequests = 2
	plus2 := time.FixedZone("x", 2*3600)
	r.clock.set(time.Date(2026, 3, 5, 1, 59, 59, 0, plus2)) // 23:59:59 UTC on the 4th
	for range 5 {
		if rec := postCheck(r.h, "application/json", capBody("1.0.0")); rec.Code != 200 || rec.Body.String() != wanderJSON {
			t.Fatalf("status %d", rec.Code)
		}
	}
	if n := len(r.counter.all()); n != 2 {
		t.Fatalf("counted %d", n)
	}
	if n := capLines(r.logs.String()); n != 1 {
		t.Fatalf("cap lines %d", n)
	}
	if !strings.Contains(r.logs.String(), `"cap":"requests"`) {
		t.Errorf("log %s", r.logs.String())
	}
	r.clock.set(time.Date(2026, 3, 5, 2, 0, 0, 0, plus2)) // midnight UTC
	for range 3 {
		postCheck(r.h, "application/json", capBody("1.0.0"))
	}
	got := r.counter.all()
	if len(got) != 4 || got[3].Day != "2026-03-05" {
		t.Fatalf("after midnight: %+v", got)
	}
	if n := capLines(r.logs.String()); n != 2 {
		t.Fatalf("cap lines after reset %d", n)
	}
}

func TestCheckVersionCap(t *testing.T) {
	r := newCheckRig(t)
	r.srv.caps["wander"].maxVersions = 2
	for _, v := range []string{"1.0.0", "1.0.1", "1.0.2", "1.0.3", "1.0.0"} {
		if rec := postCheck(r.h, "application/json", capBody(v)); rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
	}
	if n := len(r.counter.all()); n != 3 {
		t.Fatalf("counted %d", n)
	}
	if n := capLines(r.logs.String()); n != 1 || !strings.Contains(r.logs.String(), `"cap":"versions"`) {
		t.Fatalf("log %s", r.logs.String())
	}
}

func TestCheckUncountedRequestsUseNoBudget(t *testing.T) {
	r := newCheckRig(t)
	r.srv.caps["wander"].maxRequests = 1
	for range 3 {
		postCheck(r.h, "application/json", `{"version":"1.0.0","os":"linux","arch":"amd64","role":"client"}`)
	}
	if rec := postCheck(r.h, "application/json", capBody("1.0.0")); rec.Code != 200 || len(r.counter.all()) != 1 {
		t.Fatal("anonymous checks consumed budget")
	}
}

func TestCheckConcurrentCap(t *testing.T) {
	r := newCheckRig(t)
	r.srv.caps["wander"].maxRequests = 10
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			if rec := postCheck(r.h, "application/json", capBody("1.0.0")); rec.Code != 200 {
				t.Errorf("status %d", rec.Code)
			}
		})
	}
	wg.Wait()
	if n := len(r.counter.all()); n != 10 {
		t.Fatalf("counted %d", n)
	}
	if n := capLines(r.logs.String()); n != 1 {
		t.Fatalf("cap lines %d", n)
	}
}

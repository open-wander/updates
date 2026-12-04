package updatecheck_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/open-wander/updates/updatecheck"
)

func TestScheduleBounds(t *testing.T) {
	lo := func(n int64) int64 { return 0 }
	hi := func(n int64) int64 { return n - 1 }
	tests := []struct {
		name string
		got  time.Duration
		want time.Duration
	}{
		{"first low", updatecheck.FirstDelay(lo), 0},
		{"first high", updatecheck.FirstDelay(hi), 30 * time.Second},
		{"next low", updatecheck.NextInterval(lo), 23 * time.Hour},
		{"next high", updatecheck.NextInterval(hi), 25 * time.Hour},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.want)
		}
	}
}

func TestDefaultRandStaysInBounds(t *testing.T) {
	for range 200 {
		if d := updatecheck.FirstDelay(nil); d < 0 || d > 30*time.Second {
			t.Fatalf("FirstDelay = %v", d)
		}
		if d := updatecheck.NextInterval(nil); d < 23*time.Hour || d > 25*time.Hour {
			t.Fatalf("NextInterval = %v", d)
		}
	}
	for _, n := range []int64{1, 2, 1000} {
		if v := updatecheck.CryptoRand(n); v < 0 || v >= n {
			t.Fatalf("CryptoRand(%d) = %d", n, v)
		}
	}
}

// fakeTimer hands out one channel per requested delay and records them.
type fakeTimer struct {
	delays []time.Duration
	chans  chan chan time.Time
}

func newFakeTimer() *fakeTimer { return &fakeTimer{chans: make(chan chan time.Time, 16)} }

func (f *fakeTimer) after(d time.Duration) <-chan time.Time {
	f.delays = append(f.delays, d)
	c := make(chan time.Time, 1)
	f.chans <- c
	return c
}

func TestRunSchedulesAndSurvivesFailures(t *testing.T) {
	ft := newFakeTimer()
	calls := make(chan int, 16)
	n := 0
	check := func(context.Context) error {
		n++
		calls <- n
		switch n {
		case 1:
			return errors.New("boom")
		case 2:
			panic("boom")
		}
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		updatecheck.Run(ctx, check, updatecheck.Options{Rand: func(n int64) int64 { return n - 1 }, After: ft.after})
	}()
	for i := 1; i <= 3; i++ {
		(<-ft.chans) <- time.Now()
		if got := <-calls; got != i {
			t.Fatalf("call %d, want %d", got, i)
		}
	}
	<-ft.chans // the loop is waiting for a fourth tick
	cancel()
	<-done
	want := []time.Duration{30 * time.Second, 25 * time.Hour, 25 * time.Hour, 25 * time.Hour}
	if len(ft.delays) != len(want) {
		t.Fatalf("delays = %v", ft.delays)
	}
	for i := range want {
		if ft.delays[i] != want[i] {
			t.Errorf("delay %d = %v, want %v", i, ft.delays[i], want[i])
		}
	}
}

func TestRunCancelledBeforeFirstCheck(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	never := func(time.Duration) <-chan time.Time { return nil }
	updatecheck.Run(ctx, func(context.Context) error { called = true; return nil }, updatecheck.Options{After: never})
	if called {
		t.Fatal("check ran after cancellation")
	}
}

func TestRunDoesNotCheckWhenTimerAndCancelRace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ready := func(time.Duration) <-chan time.Time {
		c := make(chan time.Time, 1)
		c <- time.Now()
		return c
	}
	called := false
	updatecheck.Run(ctx, func(context.Context) error { called = true; return nil }, updatecheck.Options{After: ready})
	if called {
		t.Fatal("check ran after cancellation")
	}
}

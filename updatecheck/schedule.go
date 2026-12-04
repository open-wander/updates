package updatecheck

import (
	"context"
	"crypto/rand"
	"math/big"
	"time"
)

const (
	maxFirstDelay = 30 * time.Second
	baseInterval  = 24 * time.Hour
	jitter        = time.Hour
)

// Rand returns a uniform value in [0, n).
type Rand func(n int64) int64

// CryptoRand draws from crypto/rand. One draw a day costs nothing, and it
// keeps gosec's weak-random rule quiet without a suppression. On a read error
// it returns the midpoint: the check still runs, only without spread.
func CryptoRand(n int64) int64 {
	v, err := rand.Int(rand.Reader, big.NewInt(n))
	if err != nil {
		return n / 2
	}
	return v.Int64()
}

// FirstDelay is uniform in [0, 30s], so a fleet restarting together does not
// call the service at once.
func FirstDelay(r Rand) time.Duration {
	if r == nil {
		r = CryptoRand
	}
	return time.Duration(r(int64(maxFirstDelay) + 1))
}

// NextInterval is 24h with up to an hour of jitter either way.
func NextInterval(r Rand) time.Duration {
	if r == nil {
		r = CryptoRand
	}
	return baseInterval - jitter + time.Duration(r(int64(2*jitter)+1))
}

// Options injects the sources of randomness and time. Zero values use
// CryptoRand and time.After.
type Options struct {
	Rand  Rand
	After func(time.Duration) <-chan time.Time
}

// Run calls check after FirstDelay and then every NextInterval until ctx is
// cancelled. It blocks, so callers start it with go. A panic or an error from
// check is dropped, because a client stays silent when anything fails.
func Run(ctx context.Context, check func(context.Context) error, opts Options) {
	after := opts.After
	if after == nil {
		after = time.After
	}
	delay := FirstDelay(opts.Rand)
	for {
		select {
		case <-ctx.Done():
			return
		case <-after(delay):
		}
		if ctx.Err() != nil {
			return
		}
		runCheck(ctx, check)
		delay = NextInterval(opts.Rand)
	}
}

func runCheck(ctx context.Context, check func(context.Context) error) {
	defer func() { _ = recover() }()
	_ = check(ctx)
}

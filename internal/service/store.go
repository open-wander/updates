package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/open-wander/updates/productfile"
)

// Entry is one product's file: the exact bytes that are served, so a client
// sees what the generator wrote, and the parsed form for later checks.
type Entry struct {
	Bytes []byte
	File  *productfile.File
}

// Products is the read side of the store that the handlers use.
type Products interface {
	Get(product string) (Entry, bool)
	// Ready reports whether every product has a good copy.
	Ready() bool
}

// Store holds the last good copy of every product file. The map is replaced
// whole on each reload and never mutated once published, so readers need no
// lock.
type Store struct {
	src     Source
	logger  *slog.Logger
	entries atomic.Pointer[map[string]Entry]
}

func NewStore(src Source, logger *slog.Logger) *Store {
	return &Store{src: src, logger: logger}
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func (s *Store) Get(product string) (Entry, bool) {
	m := s.entries.Load()
	if m == nil {
		return Entry{}, false
	}
	e, ok := (*m)[product]
	return e, ok
}

func (s *Store) Ready() bool {
	m := s.entries.Load()
	if m == nil {
		return false
	}
	for _, p := range productfile.Products() {
		if _, ok := (*m)[p]; !ok {
			return false
		}
	}
	return true
}

// fetchOne fetches and validates one product. Parse errors are reduced to a
// class because they can quote the untrusted content.
func (s *Store) fetchOne(ctx context.Context, product string) (Entry, error) {
	data, err := s.src.Fetch(ctx, product)
	if err != nil {
		var fe *FetchError
		if errors.As(err, &fe) {
			return Entry{}, fe
		}
		return Entry{}, &FetchError{Product: product, Class: classFetch}
	}
	f, err := productfile.Parse(data)
	if err != nil {
		return Entry{}, &FetchError{Product: product, Class: classParse}
	}
	if f.Product != product {
		return Entry{}, &FetchError{Product: product, Class: classMismatch}
	}
	return Entry{Bytes: data, File: f}, nil
}

// Load fetches every product and publishes them together, or publishes
// nothing and returns the first failure.
func (s *Store) Load(ctx context.Context) error {
	m := make(map[string]Entry)
	for _, p := range productfile.Products() {
		e, err := s.fetchOne(ctx, p)
		if err != nil {
			return err
		}
		m[p] = e
	}
	s.entries.Store(&m)
	return nil
}

// Startup calls Load up to attempts times, calling wait(ctx, n) between
// failures with n counting from 1. A wait error stops the retries.
func (s *Store) Startup(ctx context.Context, attempts int, wait func(ctx context.Context, n int) error) error {
	var err error
	for n := 1; n <= attempts; n++ {
		if err = s.Load(ctx); err == nil {
			return nil
		}
		if n == attempts {
			break
		}
		if werr := wait(ctx, n); werr != nil {
			return errors.Join(err, werr)
		}
	}
	return err
}

// Reload refreshes every product. A failure keeps that product's previous
// copy and logs the product and the failure class, nothing else.
func (s *Store) Reload(ctx context.Context) {
	next := make(map[string]Entry)
	if old := s.entries.Load(); old != nil {
		for k, v := range *old {
			next[k] = v
		}
	}
	for _, p := range productfile.Products() {
		e, err := s.fetchOne(ctx, p)
		if err != nil {
			reason := classFetch
			var fe *FetchError
			if errors.As(err, &fe) {
				reason = fe.Class
			}
			s.logger.Warn("product reload failed", "product", p, "reason", reason)
			continue
		}
		next[p] = e
	}
	s.entries.Store(&next)
}

// Run reloads on every tick until ctx ends. The caller owns the ticker so
// tests can drive it.
func (s *Store) Run(ctx context.Context, ticks <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			s.Reload(ctx)
		}
	}
}

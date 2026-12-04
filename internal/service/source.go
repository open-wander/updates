// Package service serves product files over HTTP. It reads no request data
// beyond the method and path: no address, no headers, no query.
package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/open-wander/updates/productfile"
)

// Failure classes. They are all that reaches an error message or a log line,
// so no URL, path or file content can leak through them.
const (
	classFetch    = "fetch"
	classStatus   = "status"
	classSize     = "size"
	classParse    = "parse"
	classMismatch = "product-mismatch"
)

// FetchError reports why a product file could not be loaded.
type FetchError struct {
	Product string
	Class   string
}

func (e *FetchError) Error() string {
	return fmt.Sprintf("product %s: %s failure", e.Product, e.Class)
}

// Source fetches the raw bytes of one product's latest.json.
type Source interface {
	Fetch(ctx context.Context, product string) ([]byte, error)
}

const fetchTimeout = 10 * time.Second

// readLimited reads at most productfile.MaxSize bytes and treats anything
// longer as an error, without buffering an unbounded body.
func readLimited(product string, r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, productfile.MaxSize+1))
	if err != nil {
		return nil, &FetchError{Product: product, Class: classFetch}
	}
	if len(data) > productfile.MaxSize {
		return nil, &FetchError{Product: product, Class: classSize}
	}
	return data, nil
}

type httpSource struct {
	base   *url.URL
	client *http.Client
}

// NewHTTPSource fetches over https only. The client is copied so the caller's
// own settings are untouched; redirects are never followed because the source
// is a fixed location and a redirect would send the service elsewhere.
func NewHTTPSource(base string, client *http.Client) (Source, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return nil, errors.New("source must be an https URL or a local directory")
	}
	c := http.Client{}
	if client != nil {
		c = *client
	}
	c.Timeout = fetchTimeout
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &httpSource{base: u, client: &c}, nil
}

func (s *httpSource) Fetch(ctx context.Context, product string) ([]byte, error) {
	// Only names from productfile.Products reach here; anything else is
	// refused rather than joined into a path.
	if _, ok := productfile.Components[product]; !ok {
		return nil, &FetchError{Product: product, Class: classFetch}
	}
	u := *s.base
	u.Path = strings.TrimSuffix(u.Path, "/") + "/v1/" + product + "/latest.json"
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, &FetchError{Product: product, Class: classFetch}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		// err is a *url.Error that carries the URL, so it is dropped here.
		return nil, &FetchError{Product: product, Class: classFetch}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &FetchError{Product: product, Class: classStatus}
	}
	return readLimited(product, resp.Body)
}

type dirSource struct{ root *os.Root }

// NewDirSource reads from a local directory holding v1/<product>/latest.json.
// os.Root keeps every open inside the directory.
func NewDirSource(dir string) (Source, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("cannot open source directory")
	}
	return &dirSource{root: root}, nil
}

func (s *dirSource) Fetch(_ context.Context, product string) ([]byte, error) {
	f, err := s.root.Open("v1/" + product + "/latest.json")
	if err != nil {
		return nil, &FetchError{Product: product, Class: classFetch}
	}
	defer f.Close()
	return readLimited(product, f)
}

// NewSource picks the source: dir wins, then a file:// base, else https.
func NewSource(base, dir string, client *http.Client) (Source, error) {
	if dir == "" {
		if p, ok := strings.CutPrefix(base, "file://"); ok {
			dir = p
		}
	}
	if dir != "" {
		return NewDirSource(dir)
	}
	return NewHTTPSource(base, client)
}

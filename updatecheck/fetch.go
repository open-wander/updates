package updatecheck

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/open-wander/updates/productfile"
)

// DefaultBaseURL is the production update service.
const DefaultBaseURL = "https://updates.openwander.org"

const timeout = 10 * time.Second

// Client fetches product files. The zero value works against production once
// UserAgent is set.
type Client struct {
	// BaseURL defaults to DefaultBaseURL. Only https is accepted.
	BaseURL string
	// UserAgent is sent as given, for example "Wander/1.2.3".
	UserAgent string
	// HTTPClient is optional; tests pass an httptest TLS client. It is
	// copied, never modified.
	HTTPClient *http.Client
}

// Latest fetches /v1/<product>/latest.json with GET.
func (c *Client) Latest(ctx context.Context, product string) (*productfile.File, error) {
	if !slices.Contains(productfile.Products(), product) {
		return nil, errors.New("updatecheck: unknown product")
	}
	u, err := c.endpoint("v1", product, "latest.json")
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodGet, u, nil, product)
}

// Check posts body, which the caller builds, to /v1/check. The reply is
// always the Wander product file.
func (c *Client) Check(ctx context.Context, body []byte) (*productfile.File, error) {
	u, err := c.endpoint("v1", "check")
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodPost, u, body, "wander")
}

// CheckProduct posts body, which the caller builds, to /v1/<product>/check.
// The reply is that product's file, and the service counts the check when the
// body carries an instance ID. An unknown product sends nothing.
func (c *Client) CheckProduct(ctx context.Context, product string, body []byte) (*productfile.File, error) {
	if !slices.Contains(productfile.Products(), product) {
		return nil, errors.New("updatecheck: unknown product")
	}
	u, err := c.endpoint("v1", product, "check")
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodPost, u, body, product)
}

func (c *Client) endpoint(elem ...string) (string, error) {
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	pu, err := url.Parse(base)
	if err != nil || pu.Scheme != "https" || pu.Host == "" || pu.User != nil {
		return "", errors.New("updatecheck: base URL must be an https URL without credentials")
	}
	// The elements are fixed strings or a product checked against the known
	// list, so none needs escaping.
	pu.Path = strings.TrimSuffix(pu.Path, "/") + "/" + strings.Join(elem, "/")
	pu.RawPath, pu.RawQuery, pu.Fragment = "", "", ""
	return pu.String(), nil
}

// httpClient returns a copy that always has the timeout and never follows a
// redirect, whatever the caller's client says.
func (c *Client) httpClient() *http.Client {
	var hc http.Client
	if c.HTTPClient != nil {
		hc = *c.HTTPClient
	}
	hc.Timeout = timeout
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &hc
}

func (c *Client) do(ctx context.Context, method, u string, body []byte, product string) (*productfile.File, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, errors.New("updatecheck: cannot build request")
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("updatecheck: request failed")
	}
	defer func() {
		// Drain a bounded amount so the connection can be reused.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, productfile.MaxSize))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, &StatusError{Code: resp.StatusCode}
	}
	mt, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return nil, errors.New("updatecheck: reply is not application/json")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, productfile.MaxSize+1))
	if err != nil {
		return nil, errors.New("updatecheck: cannot read reply")
	}
	if len(data) > productfile.MaxSize {
		return nil, errors.New("updatecheck: reply exceeds the size limit")
	}
	return productfile.ParseLenient(product, data)
}

// StatusError is a reply other than 200, which includes any redirect.
type StatusError struct{ Code int }

func (e *StatusError) Error() string {
	return "updatecheck: unexpected status " + strconv.Itoa(e.Code)
}

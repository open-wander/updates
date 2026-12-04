package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultAPI = "https://api.github.com"
	apiVersion = "2022-11-28"
	userAgent  = "open-wander-updates-generator"
	// maxPages caps pagination per endpoint. Reaching it is an error rather
	// than a truncation, because a dropped advisory page would hide a risk.
	maxPages = 5
	maxBody  = 8 << 20
)

// client talks to the GitHub REST API. The token is sent only to the host of
// base: follow-up links on another host and every redirect are refused.
type client struct {
	base  *url.URL
	token string
	hc    *http.Client
}

func newClient(base, token string) (*client, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("invalid API base URL")
	}
	// A token is only ever sent over TLS, except to a loopback test server.
	if token != "" && u.Scheme != "https" && !isLoopback(u.Hostname()) {
		return nil, errors.New("API base URL must be https when a token is set")
	}
	return &client{
		base:  u,
		token: token,
		hc: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// getPages fetches path and every following page. Errors name the endpoint
// and status only, never the response body, the full URL or the token.
func (c *client) getPages(ctx context.Context, path string, query url.Values) ([][]byte, error) {
	u := *c.base
	u.Path = strings.TrimRight(c.base.Path, "/") + path
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("per_page", "100")
	u.RawQuery = q.Encode()

	var pages [][]byte
	next := u.String()
	for next != "" {
		if len(pages) == maxPages {
			return nil, fmt.Errorf("GET %s: more than %d pages", path, maxPages)
		}
		body, link, err := c.get(ctx, path, next)
		if err != nil {
			return nil, err
		}
		pages = append(pages, body)
		next, err = c.nextURL(path, link)
		if err != nil {
			return nil, err
		}
	}
	return pages, nil
}

func (c *client) get(ctx context.Context, path, target string) (body []byte, link string, err error) {
	// The target is the configured base or a next link on the same scheme and
	// host (checked in nextURL), and redirects are refused, so the token
	// cannot reach another host.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil) // #nosec G704 -- same-host links only, redirects refused
	if err != nil {
		return nil, "", fmt.Errorf("GET %s: invalid request", path)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("User-Agent", userAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.hc.Do(req) // #nosec G704 -- see above
	if err != nil {
		return nil, "", fmt.Errorf("GET %s: request failed", path)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("GET %s: status %d", path, resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, "", fmt.Errorf("GET %s: reading response failed", path)
	}
	if len(body) > maxBody {
		return nil, "", fmt.Errorf("GET %s: response too large", path)
	}
	return body, resp.Header.Get("Link"), nil
}

// nextURL returns the rel="next" target of a Link header, or "" when there is
// none. A target on another scheme or host is an error.
func (c *client) nextURL(path, header string) (string, error) {
	for part := range strings.SplitSeq(header, ",") {
		target, params, ok := strings.Cut(strings.TrimSpace(part), ">")
		if !ok || !strings.HasPrefix(target, "<") {
			continue
		}
		isNext := false
		for p := range strings.SplitSeq(params, ";") {
			if strings.ReplaceAll(strings.TrimSpace(p), " ", "") == `rel="next"` {
				isNext = true
			}
		}
		if !isNext {
			continue
		}
		u, err := url.Parse(target[1:])
		if err != nil || u.Scheme != c.base.Scheme || u.Host != c.base.Host {
			return "", fmt.Errorf("GET %s: next link leaves the API host", path)
		}
		return u.String(), nil
	}
	return "", nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

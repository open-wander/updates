package service

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"time"

	"github.com/open-wander/updates/internal/semver"
	"github.com/open-wander/updates/productfile"
)

const maxCheckBody = 1024

// Fixed bodies: nothing submitted is ever echoed.
const (
	msgBadRequest  = "bad request"
	msgBadMedia    = "unsupported media type"
	msgTooLarge    = "request too large"
	msgUnavailable = "unavailable"
)

// checkRequest uses pointers for the optional members so that absent (nil)
// differs from an empty string, which is invalid.
type checkRequest struct {
	Version    string  `json:"version"`
	OS         string  `json:"os"`
	Arch       string  `json:"arch"`
	Role       string  `json:"role"`
	InstanceID *string `json:"instance_id"`
	ClusterID  *string `json:"cluster_id"`
}

// legacyCheckProduct is the product the route that predates per-product
// checks (/v1/check) answers for.
const legacyCheckProduct = "wander"

// clusterRole names, per product, the one role whose checks may carry a
// cluster ID. Only Wander servers report clusters; every other product
// refuses cluster_id outright so a check can never link installs.
var clusterRole = map[string]string{"wander": "server"}

func (s *Server) checkLegacy(w http.ResponseWriter, r *http.Request) {
	s.serveCheck(w, r, legacyCheckProduct)
}

// checkProduct answers 404 before looking at the body, so an unknown product
// gets the same fixed reply whatever was sent. The path value is only ever
// used as a lookup key, never written anywhere.
func (s *Server) checkProduct(w http.ResponseWriter, r *http.Request) {
	product := r.PathValue("product")
	if _, ok := productfile.Components[product]; !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.serveCheck(w, r, product)
}

// serveCheck handles a check for product, which must be a key of
// productfile.Components.
func (s *Server) serveCheck(w http.ResponseWriter, r *http.Request, product string) {
	if !jsonContentType(r.Header.Get("Content-Type")) {
		http.Error(w, msgBadMedia, http.StatusUnsupportedMediaType)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCheckBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, msgTooLarge, http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, msgBadRequest, http.StatusBadRequest)
		return
	}
	c, ok := parseCheck(product, body)
	if !ok {
		http.Error(w, msgBadRequest, http.StatusBadRequest)
		return
	}
	c.Product = product
	e, ok := s.products.Get(product)
	if !ok {
		http.Error(w, msgUnavailable, http.StatusServiceUnavailable)
		return
	}
	s.count(r, c)
	writeEntry(w, e, "no-store")
}

// count records c unless it carries no ID or a daily cap refuses it. Failures
// never change the reply, and logs carry only fixed text, the cap name and an
// error class.
func (s *Server) count(r *http.Request, c Check) {
	if c.InstanceID == "" && c.ClusterID == "" {
		return
	}
	// One clock read: the caps and Check.Day must agree on the day.
	c.Day = s.now().UTC().Format(time.DateOnly)
	caps := s.caps[c.Product]
	if caps == nil {
		return
	}
	ok, hit, first := caps.admit(c.Day, c.Version)
	if !ok {
		if first {
			// Product names are not personal data and c.Product is always a
			// validated key.
			s.logger.Warn("daily cap reached", "product", c.Product, "cap", hit)
		}
		return
	}
	if err := s.counter.Record(r.Context(), c); err != nil {
		s.logger.Error("check count failed", "class", countErrorClass(err))
	}
}

// jsonContentType accepts application/json with at most a utf-8 charset.
func jsonContentType(h string) bool {
	mt, params, err := mime.ParseMediaType(h)
	if err != nil || mt != "application/json" {
		return false
	}
	for k, v := range params {
		if k != "charset" || !equalFoldASCII(v, "utf-8") {
			return false
		}
	}
	return true
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// parseCheck strictly decodes and validates a request body. The v2 decoder
// already rejects duplicate names, trailing data, invalid UTF-8 and case
// variants; null is refused first because it would otherwise look like an
// absent member.
func parseCheck(product string, body []byte) (Check, bool) {
	if hasNull(body) {
		return Check{}, false
	}
	var req checkRequest
	if err := json.Unmarshal(body, &req, json.RejectUnknownMembers(true)); err != nil {
		return Check{}, false
	}
	v := req.Version
	if len(v) > 0 && v[0] == 'v' {
		v = v[1:]
	}
	if len(v) > maxVersionLen {
		return Check{}, false
	}
	if _, err := semver.Parse(v); err != nil {
		return Check{}, false
	}
	switch req.OS {
	case "linux", "darwin", "windows", "freebsd", "other":
	default:
		return Check{}, false
	}
	switch req.Arch {
	case "amd64", "arm64", "arm", "other":
	default:
		return Check{}, false
	}
	if !slices.Contains(productfile.Components[product], req.Role) {
		return Check{}, false
	}
	c := Check{Version: v, OS: req.OS, Arch: req.Arch, Role: req.Role}
	if req.InstanceID != nil {
		if !isID(*req.InstanceID) {
			return Check{}, false
		}
		c.InstanceID = *req.InstanceID
	}
	if req.ClusterID != nil {
		if want := clusterRole[product]; want == "" || req.Role != want || !isID(*req.ClusterID) {
			return Check{}, false
		}
		c.ClusterID = *req.ClusterID
	}
	return c, true
}

// isID reports whether s is exactly 32 lowercase hex characters.
func isID(s string) bool {
	if len(s) != 32 {
		return false
	}
	for i := range len(s) {
		ch := s[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

// hasNull reports whether data contains a JSON null, or is not valid JSON.
func hasNull(data []byte) bool {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return false
		}
		if err != nil || tok.Kind() == 'n' {
			return true
		}
	}
}

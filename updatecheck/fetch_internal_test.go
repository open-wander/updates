package updatecheck

import (
	"net/http"
	"testing"
	"time"
)

func TestHTTPClientGuarantees(t *testing.T) {
	for name, hc := range map[string]*http.Client{
		"nil":            nil,
		"no timeout":     {},
		"longer timeout": {Timeout: time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			got := (&Client{HTTPClient: hc}).httpClient()
			if got.Timeout != 10*time.Second {
				t.Errorf("Timeout = %v", got.Timeout)
			}
			if got.CheckRedirect == nil || got.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
				t.Error("redirects are not refused")
			}
		})
	}
}

// Package productfile defines the Open Wander product file and validates it
// strictly, so the generator, the update service and the clients agree on what
// a valid file is.
package productfile

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"slices"
)

const (
	// MaxSize is the largest product file Parse accepts. Anything bigger is
	// refused before it is decoded.
	MaxSize = 16 << 10

	MaxAdvisories = 64
	MaxVersionLen = 64
	MaxURLLen     = 512
)

// Components lists the components each product's advisories may name. The
// schema allows any of cli, server and client for any product; limiting them
// per product is a rule only this package enforces.
var Components = map[string][]string{
	"wander": {"server", "client"},
	"ramble": {"cli", "server"},
}

// Products returns the known product names in sorted order.
func Products() []string {
	names := make([]string, 0, len(Components))
	for name := range Components {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// File is a product file. Optional members are pointers or nil-able so that a
// member that is present but empty can be told apart from one that is absent.
type File struct {
	Product         string     `json:"product"`
	Latest          string     `json:"latest"`
	ReleaseNotesURL string     `json:"release_notes_url"`
	MinSupported    *string    `json:"min_supported,omitzero"`
	Advisories      []Advisory `json:"advisories"`
}

// Advisory is one published security advisory entry.
type Advisory struct {
	ID         string   `json:"id"`
	Introduced string   `json:"introduced"`
	Fixed      *string  `json:"fixed,omitzero"`
	Severity   string   `json:"severity"`
	Components []string `json:"components,omitzero"`
	URL        string   `json:"url"`
}

// Parse decodes and validates a product file. The input is untrusted, so
// errors name the problem but never repeat the offending content.
func Parse(data []byte) (*File, error) {
	if len(data) > MaxSize {
		return nil, errors.New("productfile: input exceeds the size limit")
	}
	// The schema allows null nowhere, but the decoder would turn it into a
	// zero value and hide the difference between absent and empty.
	if err := rejectNull(data); err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(data, &f, json.RejectUnknownMembers(true)); err != nil {
		return nil, errors.New("productfile: input does not match the product file structure")
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

func rejectNull(data []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errors.New("productfile: input is not valid JSON")
		}
		if tok.Kind() == 'n' {
			return errors.New("productfile: null is not allowed")
		}
	}
}

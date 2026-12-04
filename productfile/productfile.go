// Package productfile defines the Open Wander product file and validates it
// strictly, so the generator, the update service and the clients agree on what
// a valid file is.
package productfile

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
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

// OptOutEnv names the environment variable that switches the update check off
// for each product. It has the same keys as Components.
var OptOutEnv = map[string]string{
	"wander": "WANDER_DISABLE_UPDATE_CHECK",
	"ramble": "RAMBLE_NO_UPDATE_CHECK",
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

// ParseLenient is Parse for clients. A file whose top-level members do not
// parse or validate, or whose product is not expectedProduct, is refused. An
// advisory entry that does not decode strictly or fails ValidateAdvisory is
// dropped and the rest are kept, so one bad entry cannot hide the others.
//
// A duplicate member name anywhere in the input, including inside an advisory,
// is a syntax error for the decoder and refuses the whole file.
func ParseLenient(expectedProduct string, data []byte) (*File, error) {
	if len(data) > MaxSize {
		return nil, errors.New("productfile: input exceeds the size limit")
	}
	// Optional and array members are held raw so that null can be told apart
	// from absent, as Parse does.
	var top struct {
		Product         string         `json:"product"`
		Latest          string         `json:"latest"`
		ReleaseNotesURL string         `json:"release_notes_url"`
		MinSupported    jsontext.Value `json:"min_supported"`
		Advisories      jsontext.Value `json:"advisories"`
	}
	if err := json.Unmarshal(data, &top, json.RejectUnknownMembers(true)); err != nil {
		return nil, errors.New("productfile: input does not match the product file structure")
	}
	f := File{
		Product:         top.Product,
		Latest:          top.Latest,
		ReleaseNotesURL: top.ReleaseNotesURL,
		Advisories:      []Advisory{},
	}
	if top.MinSupported != nil {
		if top.MinSupported.Kind() == 'n' {
			return nil, errors.New("productfile: null is not allowed")
		}
		var ms string
		if err := json.Unmarshal(top.MinSupported, &ms); err != nil {
			return nil, errors.New("productfile: input does not match the product file structure")
		}
		f.MinSupported = &ms
	}
	if top.Advisories == nil {
		return nil, errors.New("advisories: missing")
	}
	if top.Advisories.Kind() == 'n' {
		return nil, errors.New("productfile: null is not allowed")
	}
	var raw []jsontext.Value
	if err := json.Unmarshal(top.Advisories, &raw); err != nil {
		return nil, errors.New("productfile: input does not match the product file structure")
	}
	if len(raw) > MaxAdvisories {
		return nil, fmt.Errorf("advisories: more than %d entries", MaxAdvisories)
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	if f.Product != expectedProduct {
		return nil, errors.New("product: not the expected product")
	}
	for _, r := range raw {
		if rejectNull(r) != nil {
			continue
		}
		var a Advisory
		if json.Unmarshal(r, &a, json.RejectUnknownMembers(true)) != nil {
			continue
		}
		if ValidateAdvisory(f.Product, a) != nil {
			continue
		}
		f.Advisories = append(f.Advisories, a)
	}
	return &f, nil
}

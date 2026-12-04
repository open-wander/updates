package generator

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/open-wander/updates/productfile"
)

// Marshal renders a product file as indented JSON with a trailing newline.
// Member order follows the struct, so equal files give identical bytes.
func Marshal(f *productfile.File) ([]byte, error) {
	data, err := json.Marshal(f, jsontext.WithIndentPrefix(""), jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

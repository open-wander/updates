package generator

import (
	"bytes"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func jsonschemaUnmarshal(data []byte) (any, error) {
	return jsonschema.UnmarshalJSON(bytes.NewReader(data))
}

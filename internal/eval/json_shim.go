package eval

import "encoding/json"

// jsonUnmarshal wraps encoding/json to avoid import cycles in builtins.go.
func jsonUnmarshal(data []byte, v interface{}) error {
	return json.Unmarshal(data, v)
}

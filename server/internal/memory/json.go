package memory

import "encoding/json"

// Kept in one tiny file so storage.go stays about storage rather than codecs.
func jsonMarshal(v any) ([]byte, error)   { return json.Marshal(v) }
func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

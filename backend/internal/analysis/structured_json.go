package analysis

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// decodeStructuredJSON accepts the JSON object returned by a model even when
// the provider wraps it in a Markdown fence or a short explanatory prefix.
// It deliberately does not repair malformed JSON: ambiguous model output must
// remain retryable instead of being guessed into persistent editorial data.
func decodeStructuredJSON(raw []byte, target any) error {
	for offset := 0; ; {
		start := bytes.IndexByte(raw[offset:], '{')
		if start < 0 {
			return fmt.Errorf("structured JSON object not found")
		}
		start += offset

		decoder := json.NewDecoder(bytes.NewReader(raw[start:]))
		var object json.RawMessage
		if err := decoder.Decode(&object); err == nil && len(object) > 0 && object[0] == '{' {
			if err := json.Unmarshal(object, target); err != nil {
				return err
			}
			return nil
		}
		offset = start + 1
	}
}

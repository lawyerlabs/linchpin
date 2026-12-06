package ai

import (
	"encoding/json"
	"fmt"
)

// marshalSafe marshals v into a JSON string. Returns an error rather than
// silently discarding it — callers must not fall back to raw domain objects.
func marshalSafe(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("marshal llm-safe result: %w", err)
	}
	return string(b), nil
}

// safeRecordCount returns the number of records in a dispatch result:
// array length for list results, 1 for a single JSON object, 0 otherwise.
func safeRecordCount(result string) int {
	var arr []json.RawMessage
	if json.Unmarshal([]byte(result), &arr) == nil {
		return len(arr)
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(result), &obj) == nil {
		return 1
	}
	return 0
}

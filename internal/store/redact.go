package store

import "github.com/KunjShah95/gif/internal/guard"

// Secret redaction for persisted transcripts (docs/17 audit): tool args and
// file contents can contain keys the model wrote or read; the on-disk
// transcript must never store them in clear text. The patterns live in the
// guard package so tool output and transcripts share one redaction policy.
func redactString(s string) string {
	return guard.RedactString(s)
}

// redactValue walks payloads recursively (maps, slices, strings).
func redactValue(v any) any {
	switch t := v.(type) {
	case string:
		return redactString(t)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = redactValue(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = redactValue(val)
		}
		return out
	case []string:
		out := make([]string, len(t))
		for i, val := range t {
			out[i] = redactString(val)
		}
		return out
	default:
		return v
	}
}

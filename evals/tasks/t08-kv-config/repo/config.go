package kvconfig

// Parse reads "key=value" lines. Blank lines and lines whose first non-space
// character is '#' are ignored. Keys and values are trimmed. A non-blank line
// without '=' is an error naming the line number.
func Parse(input string) (map[string]string, error) {
	return nil, nil // TODO: implement
}

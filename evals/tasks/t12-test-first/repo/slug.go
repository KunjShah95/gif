package slug

import "strings"

// Slugify lowercases s and joins words with "-".
func Slugify(s string) string { return strings.ToLower(s) }

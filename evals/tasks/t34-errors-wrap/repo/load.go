package pkg

import (
	"errors"
	"fmt"
)

var ErrNotFound = errors.New("not found")

func Load(key string, db map[string]string) (string, error) {
	v, ok := db[key]
	if !ok {
		return "", fmt.Errorf("load %q: %v", key, ErrNotFound)
	}
	return v, nil
}

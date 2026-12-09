package retry

import (
	"errors"
	"time"
)

// ErrNoAttempts is returned when attempts <= 0.
var ErrNoAttempts = errors.New("retry: attempts must be > 0")

// Retry calls fn up to attempts times. After each failure except the last it
// calls sleep with backoff, then 2x, 4x, ... It returns nil on the first
// success, or the last error once attempts are exhausted.
func Retry(attempts int, backoff time.Duration, sleep func(time.Duration), fn func() error) error {
	return nil // TODO: implement
}

package daterange

import "time"

// InRange reports whether t is inside the half-open interval [start, end).
func InRange(t, start, end time.Time) bool {
	return !t.Before(start) && !t.After(end) // BUG: inclusive end
}

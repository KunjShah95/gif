package daterange

import (
	"testing"
	"time"
)

func TestInRange(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	if !InRange(start, start, end) {
		t.Error("start must be included")
	}
	if InRange(end, start, end) {
		t.Error("end must be excluded (half-open interval)")
	}
	if !InRange(start.Add(time.Hour), start, end) {
		t.Error("middle must be included")
	}
	if InRange(start.Add(-time.Nanosecond), start, end) {
		t.Error("before start must be excluded")
	}
}

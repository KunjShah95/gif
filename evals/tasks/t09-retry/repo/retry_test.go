package retry

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestRetry(t *testing.T) {
	boom := errors.New("boom")
	var slept []time.Duration
	sleep := func(d time.Duration) { slept = append(slept, d) }

	calls := 0
	err := Retry(4, time.Second, sleep, func() error {
		calls++
		if calls < 3 {
			return boom
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("err=%v calls=%d, want nil/3", err, calls)
	}
	if want := []time.Duration{time.Second, 2 * time.Second}; !reflect.DeepEqual(slept, want) {
		t.Fatalf("slept %v, want %v", slept, want)
	}

	slept = nil
	calls = 0
	err = Retry(3, time.Second, sleep, func() error { calls++; return boom })
	if err != boom || calls != 3 {
		t.Fatalf("err=%v calls=%d, want boom/3", err, calls)
	}
	if len(slept) != 2 {
		t.Fatalf("slept %v, want no sleep after final attempt", slept)
	}

	if err := Retry(0, time.Second, sleep, func() error { return nil }); err != ErrNoAttempts {
		t.Fatalf("got %v, want ErrNoAttempts", err)
	}
}

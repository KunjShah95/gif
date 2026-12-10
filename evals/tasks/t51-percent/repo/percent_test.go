package pkg

import (
	"testing"
)

func TestPercent(t *testing.T) {
	if Percent(1, 3) != 33.3 || Percent(1, 0) != 0 || Percent(2, 2) != 100 {
		t.Fatal(Percent(1, 3))
	}
}

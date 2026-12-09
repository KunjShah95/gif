package validate

import "testing"

func TestAgeOK(t *testing.T) {
	if err := Age(30); err != nil {
		t.Fatal(err)
	}
}

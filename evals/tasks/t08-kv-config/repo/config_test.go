package kvconfig

import "testing"

func TestParse(t *testing.T) {
	in := "# comment\n\n a = 1 \nb=two words\n  # indented comment\nc=\n"
	got, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"a": "1", "b": "two words", "c": ""}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q want %q", k, got[k], v)
		}
	}
	if _, err := Parse("ok=1\nbroken line\n"); err == nil {
		t.Error("expected an error for a line without '='")
	}
}

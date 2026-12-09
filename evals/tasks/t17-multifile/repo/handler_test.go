package app

import (
	"net/http/httptest"
	"testing"
)

func TestCount(t *testing.T) {
	s := &Store{}
	s.Add("a")
	s.Add("b")
	rec := httptest.NewRecorder()
	Routes(s).ServeHTTP(rec, httptest.NewRequest("GET", "/count", nil))
	if rec.Code != 200 || rec.Body.String() != "2" {
		t.Fatalf("code=%d body=%q", rec.Code, rec.Body.String())
	}
}

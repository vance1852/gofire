package httpapi

import "testing"

func TestAPIPolicy(t *testing.T) {
	p := APIPolicy{MaxBody: 100, MaxPage: 50}
	if p.Validate() != nil || !p.AcceptsBody(50) || p.AcceptsBody(101) || p.PageSize(100) != 50 {
		t.Fatal("api policy failed")
	}
}

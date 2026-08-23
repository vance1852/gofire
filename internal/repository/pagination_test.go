package repository

import "testing"

func TestParsePage(t *testing.T) {
	p, err := ParsePage("25", "10", "-status")
	if err != nil || p.Limit != 25 || p.Offset != 10 || !p.Desc || p.Sort != "status" {
		t.Fatalf("%#v %v", p, err)
	}
	for _, tc := range [][3]string{{"0", "", ""}, {"201", "", ""}, {"", "-1", ""}, {"", "", "name"}} {
		if _, err := ParsePage(tc[0], tc[1], tc[2]); err == nil {
			t.Fatalf("accepted %#v", tc)
		}
	}
}
func TestRequestHash(t *testing.T) {
	a := RequestHash([]byte("a"))
	b := RequestHash([]byte("b"))
	if a == b || len(a) != 64 {
		t.Fatal("hash mismatch")
	}
}

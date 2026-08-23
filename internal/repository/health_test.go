package repository

import "testing"

func TestHealthStruct(t *testing.T) {
	if (Health{}).DB != nil {
		t.Fatal("unexpected database")
	}
}

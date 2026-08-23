package repository

import "testing"

func TestCursor(t *testing.T) {
	encoded := EncodeCursor(Cursor{ID: 2, CreatedAt: 3})
	decoded, err := DecodeCursor(encoded)
	if err != nil || decoded.ID != 2 || decoded.CreatedAt != 3 || !ValidCursor(decoded) {
		t.Fatalf("%#v %v", decoded, err)
	}
}

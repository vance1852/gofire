package ash

import "testing"

func TestInventory(t *testing.T) {
	var i Inventory
	if err := i.Add("bottom", 10); err != nil {
		t.Fatal(err)
	}
	if err := i.Add("fly", 5); err != nil {
		t.Fatal(err)
	}
	if i.Total() != 15 {
		t.Fatal("total mismatch")
	}
	if err := i.Remove("bottom", 4); err != nil || i.BottomKG != 6 {
		t.Fatal(err)
	}
	if i.Remove("fly", 10) == nil {
		t.Fatal("overdraw accepted")
	}
}

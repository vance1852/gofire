package ash

import "testing"

func TestStorage(t *testing.T) {
	b := StorageBin{Code: "B", Kind: "fly", CapacityKG: 100}
	var err error
	b, err = b.Put(40)
	if err != nil || b.Available() != 60 {
		t.Fatal("storage failed")
	}
	if _, err = b.Put(70); err == nil {
		t.Fatal("overfill accepted")
	}
}

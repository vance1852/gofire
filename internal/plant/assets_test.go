package plant

import "testing"

func TestAssets(t *testing.T) {
	assets := []Asset{{Code: "F1", Name: "furnace", Category: "furnace", Active: true}, {Code: "B1", Name: "boiler", Category: "boiler", Active: false}}
	if len(ActiveAssets(assets)) != 1 || IndexAssets(assets)["F1"].Name != "furnace" {
		t.Fatal("asset index mismatch")
	}
	if (Asset{}).Validate() == nil {
		t.Fatal("empty asset accepted")
	}
}

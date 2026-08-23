package intake

import "testing"

func TestBatchProcessing(t *testing.T) {
	items := []BatchItem{{Ref: "b", KG: 60}, {Ref: "a", KG: 50}}
	if err := ValidateBatch(items); err != nil {
		t.Fatal(err)
	}
	result := ProcessBatch(items, 100)
	if result.AcceptedKG != 50 || result.RejectedKG != 60 || result.Items[0].Ref != "a" {
		t.Fatalf("%#v", result)
	}
}
func TestBatchValidation(t *testing.T) {
	if ValidateBatch(nil) == nil {
		t.Fatal("empty accepted")
	}
	if ValidateBatch([]BatchItem{{Ref: "a", KG: 1}, {Ref: "a", KG: 1}}) == nil {
		t.Fatal("duplicate accepted")
	}
}

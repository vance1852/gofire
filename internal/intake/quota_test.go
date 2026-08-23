package intake

import "testing"

func TestQuota(t *testing.T) {
	q := Quota{Daily: 100}
	var err error
	q, err = q.Reserve(40)
	if err != nil || q.Remaining() != 60 {
		t.Fatal("reserve failed")
	}
	if _, err = q.Reserve(70); err == nil {
		t.Fatal("over quota accepted")
	}
	q = q.Release(10)
	if q.Used != 30 {
		t.Fatal("release failed")
	}
}
func TestReconciliation(t *testing.T) {
	r := Reconciliation{Declared: 100, Weighed: 99, Accepted: 98}
	if r.Validate() != nil || !r.Balanced(2) {
		t.Fatal("reconciliation failed")
	}
}

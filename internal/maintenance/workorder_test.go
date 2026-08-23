package maintenance

import "testing"

func TestWorkOrderLifecycle(t *testing.T) {
	w, err := Transition(WorkOrder{Status: Open}, Assigned)
	if err != nil {
		t.Fatal(err)
	}
	w, err = Transition(w, InProgress)
	if err != nil {
		t.Fatal(err)
	}
	w, err = Transition(w, Completed)
	if err != nil || w.Status != Completed {
		t.Fatalf("got %#v %v", w, err)
	}
}

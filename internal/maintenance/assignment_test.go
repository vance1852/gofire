package maintenance

import "testing"

func TestAssignment(t *testing.T) {
	tech := []Technician{{ID: 1, Skills: map[string]bool{"furnace": true}, Active: true}}
	assigned, err := AssignTechnician(tech, "furnace")
	if err != nil || assigned.Current != 1 {
		t.Fatalf("%#v %v", assigned, err)
	}
	if _, err = AssignTechnician([]Technician{{Skills: map[string]bool{}, Active: true}}, "furnace"); err == nil {
		t.Fatal("unskilled technician assigned")
	}
}

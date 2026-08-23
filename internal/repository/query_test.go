package repository

import "testing"

func TestQueryBuilder(t *testing.T) {
	q := NewQueryBuilder().Where("plant_id=$1", 1).Where("status=$2", "open")
	sql, args := q.Build("SELECT * FROM x")
	if sql != "SELECT * FROM x WHERE plant_id=$1 AND status=$2" || len(args) != 2 {
		t.Fatalf("%s %#v", sql, args)
	}
	if Placeholder(2) != "$2" || Placeholder(0) != "" {
		t.Fatal("placeholder mismatch")
	}
}

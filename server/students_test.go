package main

import "testing"

func TestSortStudents(t *testing.T) {
	n := func(i int) *int { return &i }
	v := []StudentView{{Name: "b"}, {Name: "x", Number: n(10)}, {Name: "a"}, {Name: "y", Number: n(2)}}
	sortStudents(v)
	got := v[0].Name + v[1].Name + v[2].Name + v[3].Name
	if got != "yxab" {
		t.Fatalf("got %s, want yxab", got)
	}
}

func TestStudentLabel(t *testing.T) {
	i := 12
	if got := studentLabel(&i, "山田"); got != "12.山田" {
		t.Fatalf("got %q", got)
	}
	if got := studentLabel(nil, "山田"); got != "山田" {
		t.Fatalf("got %q", got)
	}
}

package vfs

import (
	"testing"
)

func TestEditFileUniqueness(t *testing.T) {
	v := New()
	v.Add("f.go", "foo\nfoo\nbar\n")

	err := v.EditFile("f.go", "foo", "baz")
	if err == nil {
		t.Fatal("expected error for duplicate match")
	}

	v2 := New()
	v2.Add("f.go", "alpha\nbeta\n")

	err = v2.EditFile("f.go", "gamma", "delta")
	if err == nil {
		t.Fatal("expected error for no match")
	}

	err = v2.EditFile("f.go", "alpha", "ALPHA")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	f, _ := v2.Get("f.go")
	if f.Content != "ALPHA\nbeta\n" {
		t.Fatalf("unexpected content: %q", f.Content)
	}
}

func TestSnapshot(t *testing.T) {
	v := New()
	v.Add("a.go", "original")
	snap := v.Snapshot()

	v.EditFile("a.go", "original", "modified") //nolint
	f, _ := v.Get("a.go")
	if f.Content != "modified" {
		t.Fatal("edit should have worked")
	}

	v.Restore(snap)
	f, _ = v.Get("a.go")
	if f.Content != "original" {
		t.Fatalf("restore failed, got %q", f.Content)
	}
}

func TestReadFileRange(t *testing.T) {
	v := New()
	v.Add("f.go", "line1\nline2\nline3\n")

	start, end := 2, 3
	out, err := v.ReadFile("f.go", &start, &end)
	if err != nil {
		t.Fatal(err)
	}
	if out != "line2\nline3" {
		t.Fatalf("unexpected: %q", out)
	}
}

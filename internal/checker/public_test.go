package checker

import (
	"testing"
)

func TestCheckPublicIdentifiersGo(t *testing.T) {
	original := `package foo

func MyFunc() {}
func myPrivate() {}
type MyType struct{}
`
	// Renaming MyFunc → MyFuncRenamed should be caught.
	modified := `package foo

func MyFuncRenamed() {}
func myPrivate() {}
type MyType struct{}
`
	err := CheckPublicIdentifiers("foo.go", original, modified)
	if err == nil {
		t.Fatal("expected error for renamed public identifier")
	}

	// Private rename is fine.
	modifiedPrivate := `package foo

func MyFunc() {}
func myPrivateRenamed() {}
type MyType struct{}
`
	err = CheckPublicIdentifiers("foo.go", original, modifiedPrivate)
	if err != nil {
		t.Fatalf("unexpected error for private rename: %v", err)
	}
}

func TestCheckPublicIdentifiersPython(t *testing.T) {
	original := "def public_func():\n    pass\n\ndef _private():\n    pass\n"
	modified := "def renamed_func():\n    pass\n\ndef _private():\n    pass\n"

	err := CheckPublicIdentifiers("mod.py", original, modified)
	if err == nil {
		t.Fatal("expected error for renamed public python function")
	}

	modifiedPrivateOnly := "def public_func():\n    pass\n\ndef _renamed():\n    pass\n"
	err = CheckPublicIdentifiers("mod.py", original, modifiedPrivateOnly)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestIsPublicIdentifier(t *testing.T) {
	cases := []struct {
		name, lang string
		want       bool
	}{
		{"MyFunc", "go", true},
		{"myFunc", "go", false},
		{"public_name", "python", true},
		{"_private", "python", false},
	}
	for _, c := range cases {
		got := IsPublicIdentifier(c.name, c.lang)
		if got != c.want {
			t.Errorf("IsPublicIdentifier(%q,%q) = %v, want %v", c.name, c.lang, got, c.want)
		}
	}
}

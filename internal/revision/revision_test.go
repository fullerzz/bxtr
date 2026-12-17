package revision

import (
	"strings"
	"testing"
)

func TestValidSource(t *testing.T) {
	for source, want := range map[string]bool{
		"a/.git": false, "a/.GiT..": false, "a/..": false, "a/.": false, "a/b/c": false, "/b": false,
		"Org-1/.github": true, "a/b.git": true, "Org/repo_name": true,
	} {
		if ValidSource(source) != want {
			t.Errorf("ValidSource(%q) expected %v", source, want)
		}
	}
}

func TestRevisionKinds(t *testing.T) {
	for _, kind := range Kinds() {
		if err := Validate(kind, strings.Repeat("A", 40)); err != nil {
			t.Error(err)
		}
		if Validate(kind, "") == nil {
			t.Errorf("empty %s accepted", kind)
		}
	}
}

package plugins

import (
	"strings"
	"testing"
)

func TestParseSigners(t *testing.T) {
	const entry = `return {{ source = "fullerzz/rex-plugin-sesh", tag = "v0.2.0", module = "lua/rex-sesh/init.lua",
  tools = { ["rex-sesh"] = "github:fullerzz/rex-plugin-sesh@0.2.0" }, %s }}`
	parsed, err := Parse(t.Context(), []byte(strings.Replace(entry, "%s",
		`signers = { ["rex-sesh"] = "fullerzz/rex-plugin-sesh/.github/workflows/release.yml" }`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed[0].Signers["rex-sesh"]; got != "fullerzz/rex-plugin-sesh/.github/workflows/release.yml" {
		t.Fatalf("signer = %q", got)
	}
	for _, test := range []struct{ signers, message string }{
		{`signers = { other = "fullerzz/rex-plugin-sesh/.github/workflows/release.yml" }`, `signer for "other" names no declared tool`},
		{`signers = { ["rex-sesh"] = "fullerzz/rex-plugin-sesh" }`, "OWNER/REPO/.github/workflows/FILE.yml"},
		{`signers = "fullerzz/rex-plugin-sesh/.github/workflows/release.yml"`, "signers must be a table"},
	} {
		_, err := Parse(t.Context(), []byte(strings.Replace(entry, "%s", test.signers, 1)))
		if err == nil || !strings.Contains(err.Error(), test.message) {
			t.Errorf("Parse(%s) error = %v; want %q", test.signers, err, test.message)
		}
	}
}

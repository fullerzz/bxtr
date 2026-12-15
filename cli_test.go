package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListPlugins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("PATH", "")
	if out, err := runCLI(t, "list"); err != nil || out != "" {
		t.Fatalf("missing list: %q, %v", out, err)
	}

	list := filepath.Join(dir, "bxtr", "plugins.lua")
	if err := os.Mkdir(filepath.Dir(list), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(list, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("return {}")
	if out, err := runCLI(t, "list"); err != nil || out != "" {
		t.Fatalf("empty list: %q, %v", out, err)
	}
	write(`return {
		{source="Org/Zed", tag="v1", module="init.lua"},
		{source="Org/Alpha", branch="main", scripts={run="run.lua"}},
	}`)
	if out, err := runCLI(t, "list"); err != nil || out != "Org/Zed\nOrg/Alpha\n" {
		t.Fatalf("declared plugins: %q, %v", out, err)
	}
	if out, err := runCLI(t, "list", "Org/Zed"); err == nil || out != "" {
		t.Fatalf("extra argument: %q, %v", out, err)
	}
	write("return {")
	if out, err := runCLI(t, "list"); err == nil || !strings.Contains(err.Error(), list) || out != "" {
		t.Fatalf("invalid list: %q, %v", out, err)
	}
}

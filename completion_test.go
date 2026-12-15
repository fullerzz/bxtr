package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	cmd := rootCommand()
	cmd.Writer, cmd.ErrWriter = &out, &stderr
	err := runCommand(t.Context(), cmd, args)
	if stderr.Len() != 0 {
		t.Fatalf("%q wrote to stderr: %s", args, stderr.String())
	}
	return out.String(), err
}

func complete(t *testing.T, args ...string) []string {
	t.Helper()
	out, err := runCLI(t, append([]string{"__complete"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for line := range strings.Lines(out) {
		name, _, _ := strings.Cut(strings.TrimSuffix(line, "\n"), ":")
		names = append(names, name)
	}
	return names
}

func TestShellCompletion(t *testing.T) {
	t.Setenv("HOME", "")
	for _, shell := range []string{"bash", "zsh", "fish", "pwsh"} {
		script, err := runCLI(t, "completion", shell)
		if err != nil || !strings.Contains(script, "bxtr") || !strings.Contains(script, "__complete") {
			t.Fatalf("missing %s completion script: %v", shell, err)
		}
	}
	for _, args := range [][]string{nil, {"help"}, {"-h"}, {"--help"}} {
		out, err := runCLI(t, args...)
		if err != nil || !strings.Contains(out, "completion") {
			t.Fatalf("help %q: %v, %s", args, err, out)
		}
	}
	for _, name := range []string{"list", "add", "remove", "sync", "update", "run", "tools", "doctor", "self-update", "completion"} {
		if !slices.Contains(complete(t), name) {
			t.Errorf("missing command %s", name)
		}
	}
}

func TestCompletionCandidates(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("PATH", dir)
	active := filepath.Join(dir, "bxtr", "active")
	if err := os.MkdirAll(active, 0700); err != nil {
		t.Fatal(err)
	}
	list := `return {
		{source="Org/Module", tag="v1", module="init.lua"},
		{source="Org/Tool", tag="v2", module="init.lua", tools={tool="active"}},
	}`
	if err := os.WriteFile(filepath.Join(dir, "bxtr", "plugins.lua"), []byte(list), 0600); err != nil {
		t.Fatal(err)
	}
	indexJSON := `{"org/module":{}, "org/active":{"z":"z.lua","a":"a.lua","a:b":"b.lua","bad\nname":"c.lua"}}`
	if err := os.WriteFile(filepath.Join(active, "scripts.json"), []byte(indexJSON), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"completion", "bash zsh fish pwsh"},
		{"tools", "install"},
		{"tools install", "Org/Tool"},
		{"tools install Org/Tool", ""},
		{"sync --re", "--reload"},
		{"update", "Org/Module Org/Tool"},
		{"update --reload", "Org/Module Org/Tool"},
		{"update Org/Module --re", "--reload"},
		{"update Org/Module", ""},
		{"update --", "--check --latest --reload --help"},
		{"remove", "Org/Module Org/Tool"},
		{"remove Org/Module --re", "--reload"},
		{"add --s", "--script --signer"},
		{"add owner/repo", ""},
		{"self-update --", "--check --help"},
		{"run", "org/active"},
		{"run Org/Active", "a z"},
		{"run org/unknown", ""},
		{"run org/active a", ""},
		{"run org/active a --", ""},
		{"run org/active a -- --re", ""},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got := complete(t, strings.Fields(tc.input)...)
			if !slices.Equal(got, strings.Fields(tc.want)) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCompletionWithoutInstallation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	for _, args := range [][]string{{"clean"}, {"update"}, {"remove"}, {"add"}, {"doctor"}, {"tools", "install"}, {"run", "owner/repo", "echo"}, {"run", "owner/repo", "echo", "--", "--generate-shell-completion"}} {
		if got := complete(t, args...); len(got) != 0 {
			t.Errorf("%q returned %q", args, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "bxtr")); !os.IsNotExist(err) {
		t.Fatalf("completion touched installation: %v", err)
	}
}

func TestInvalidCommandArguments(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	for _, input := range []string{
		"unknown", "init extra", "entry", "clean extra", "tools", "tools install a b",
		"run owner/repo", "sync owner/repo", "update a b", "update --reload --reload",
		"--version clean", "completion other", "completion bash extra",
		"add", "add a b", "add not-a-repository", "add owner/repo --tag v1 --branch main", "add owner/repo --tag v1 --tag v2",
		"add owner/repo --script echo", "add owner/repo --tool =spec", "add owner/repo --tool a=b --tool a=c",
		"remove", "remove a b", "update --check --latest", "update --check --reload",
		"doctor extra", "self-update extra", "self-update --check --check",
	} {
		if out, err := runCLI(t, strings.Fields(input)...); err == nil || out != "" {
			t.Errorf("%q: got %q, %v", input, out, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "bxtr")); !os.IsNotExist(err) {
		t.Fatalf("invalid command touched installation: %v", err)
	}
}

func TestShellWrappers(t *testing.T) {
	dir := t.TempDir()
	// Only return a match for the exact request, including the protocol
	// prefix and the literal repository without shell quotes.
	stub := `#!/bin/sh
if [ "$#" = 3 ] && [ "$1" = __complete ] && [ "$2" = run ] && [ "$3" = owner/repo ]; then
  echo say
elif [ "$#" = 4 ] && [ "$1" = __complete ] && [ "$2" = update ] && [ "$3" = '$repo' ] && [ "$4" = --re ]; then
  echo --reload
fi
`
	if err := os.WriteFile(filepath.Join(dir, "bxtr"), []byte(stub), 0700); err != nil { // #nosec G306 -- private executable fixture.
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", dir)
	for _, tc := range []struct {
		shell string
		args  []string
	}{
		{"bash", []string{"--noprofile", "--norc", "-c", `
source completions/bxtr.bash
COMP_WORDS=(bxtr run '"owner/repo"' sa -- arg)
COMP_CWORD=3
_bxtr
echo "${COMPREPLY[@]}"`}},
		{"zsh", []string{"-f", "-c", `
compdef() { :; }
_describe() { print -rl -- "${(@P)2}"; }
source completions/bxtr.zsh
words=(bxtr run owner/repo sa -- arg)
CURRENT=4 PREFIX=sa
_bxtr`}},
		{"fish", []string{"--no-config", "-c", `
source completions/bxtr.fish
complete -C 'bxtr run owner/repo sa'`}},
		{"pwsh", []string{"-NoProfile", "-NonInteractive", "-Command", `
. ./completions/bxtr.ps1
$repo = 'owner/repo'
$line = 'bxtr update $repo --re'
if ((TabExpansion2 $line $line.Length).CompletionMatches.CompletionText -ne '--reload') {
  throw 'Expected --reload after a repository variable'
}
$line = 'bxtr run "owner/repo" sa'
(TabExpansion2 $line $line.Length).CompletionMatches.CompletionText`}},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			if _, err := exec.LookPath(tc.shell); err != nil {
				t.Skip(err)
			}
			out, err := exec.CommandContext(t.Context(), tc.shell, tc.args...).CombinedOutput() // #nosec G204 -- fixed shell fixtures.
			if err != nil || strings.TrimSpace(string(out)) != "say" {
				t.Fatalf("completion returned %q, %v", out, err)
			}
		})
	}
}

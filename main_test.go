package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The helper process goes through the ordinary dispatch path, including exec.
func TestScriptProcessOwnership(t *testing.T) {
	if os.Getenv("BXTR_SCRIPT_HELPER") == "1" {
		if err := dispatch(context.Background(), []string{"run", "owner/repo", "wait", "--", "--help", "two words", "", "--reload", "--generate-shell-completion"}); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	ready := filepath.Join(dir, "ready")
	t.Setenv("BXTR_READY", ready)
	active := filepath.Join(dir, "bxtr", "generations", "generation-test")
	if err := os.MkdirAll(active, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("generations/generation-test", filepath.Join(dir, "bxtr", "active")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(active, "pins.json"), []byte(`{"version":1,"plugins":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(active, "scripts.json"), []byte(`{"owner/repo":{"wait":"wait.lua"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	rex := `#!/bin/sh
printf '%s\n' "$@" > "$BXTR_READY.args"
echo $$ > "$BXTR_READY"
exec sleep 20
`
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(rex), 0700); err != nil { // #nosec G306 -- private executable test fixture.
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "-test.run=^TestScriptProcessOwnership$") // #nosec G204 -- re-exec this test binary.
	cmd.Env = append(os.Environ(), "BXTR_SCRIPT_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, _ := os.ReadFile(ready) // #nosec G304 -- ready is inside the private test directory.
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			if pid != cmd.Process.Pid {
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Fatalf("Rex PID %d differs from bxtr PID %d", pid, cmd.Process.Pid)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Rex never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	args, err := os.ReadFile(ready + ".args") // #nosec G304 -- recorded by the Rex fixture in the private test directory.
	if err != nil || string(args) != "do\nwait.lua\n--help\ntwo words\n\n--reload\n--generate-shell-completion\n" {
		t.Fatalf("Rex arguments %q: %v", args, err)
	}
	a, err := settings()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.Clean(); err == nil || !strings.Contains(err.Error(), "script is running") {
		t.Fatalf("missing script lease: %v", err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Fatalf("expected SIGTERM, got %v", err)
	}
	if err := a.store.Clean(); err != nil {
		t.Fatal(err)
	}
}

func TestVersionPrintsInjectedVersion(t *testing.T) {
	old := version
	version = "1.2.3"
	t.Cleanup(func() { version = old })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	err = dispatch(context.Background(), []string{"--version"})
	os.Stdout = stdout
	_ = w.Close()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); got != "bxtr 1.2.3\n" {
		t.Fatalf("bxtr --version printed %q", got)
	}
	if err := dispatch(context.Background(), []string{"--version", "extra"}); err == nil {
		t.Fatal("bxtr --version accepted an extra argument")
	}
}

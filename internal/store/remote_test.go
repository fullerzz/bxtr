package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestListRemote(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...) // #nosec G204 -- The test supplies Git arguments for its temporary repository.
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "--initial-branch=trunk")
	runGit("config", "user.name", "Fixture")
	runGit("config", "user.email", "fixture@example.invalid")
	runGit("config", "commit.gpgsign", "false")
	runGit("config", "tag.gpgsign", "false")
	runGit("commit", "--allow-empty", "-m", "first")
	first := runGit("rev-parse", "HEAD")
	runGit("tag", "-a", "-m", "release", "v1.0.0")
	runGit("tag", "v1")
	runGit("commit", "--allow-empty", "-m", "second")
	second := runGit("rev-parse", "HEAD")
	runGit("tag", "v1.1.0")
	runGit("tag", "1.1.0")
	runGit("tag", "v1.2.0-rc.1")
	runGit("tag", "nightly")
	runGit("branch", "feature/x", first)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+repo+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/owner/repo.git")

	remote, err := ListRemote(t.Context(), "owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	if remote.Default != "trunk" || remote.Branches["trunk"] != second || remote.Branches["feature/x"] != first {
		t.Fatalf("branches: %+v", remote)
	}
	if remote.Tags["v1.0.0"] != first || remote.Tags["v1.1.0"] != second || len(remote.Tags) != 6 {
		t.Fatalf("an annotated tag must resolve to its commit: %v", remote.Tags)
	}
	if got := remote.Commit(Ref{Kind: "tag", Value: "v1.0.0"}); got != first {
		t.Fatalf("Commit = %q", got)
	}
	if got := remote.LatestTag(); got != "v1.1.0" {
		t.Fatalf("LatestTag = %q", got)
	}
	for current, want := range map[string]string{
		"v1.0.0":      "v1.1.0",
		"1.0.0":       "1.1.0",
		"v1.1.0":      "",
		"v1.1.0-rc.1": "v1.2.0-rc.1",
		"v1":          "",
		"nightly":     "",
	} {
		if got := remote.NewerTag(current); got != want {
			t.Errorf("NewerTag(%q) = %q, want %q", current, got, want)
		}
	}
	if _, err := ListRemote(t.Context(), "owner/missing/extra"); err == nil {
		t.Fatal("ListRemote accepted an invalid repository")
	}
}

func TestVerifyDoesNotFetch(t *testing.T) {
	s := Store{Root: t.TempDir()}
	pin := Pin{Ref{Source: "owner/repo", Kind: "branch", Value: "main"}, strings.Repeat("1", 40)}
	if err := s.Verify(t.Context(), pin); !errors.Is(err, ErrNoCheckout) {
		t.Fatalf("Verify of a missing checkout = %v", err)
	}
	if err := os.MkdirAll(s.checkoutPath(pin), 0o700); err != nil {
		t.Fatal(err)
	}
	// A directory without Git metadata is damaged, not absent.
	if err := s.Verify(t.Context(), pin); err == nil || errors.Is(err, ErrNoCheckout) || !strings.Contains(err.Error(), "failed integrity verification") {
		t.Fatalf("Verify of an invalid checkout = %v", err)
	}
}

func TestWriteFileKeepsSymlinkAndMode(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "plugins.lua")
	link := filepath.Join(dir, "plugins.lua")
	if err := os.Mkdir(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, target, "old")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v", err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o600 || mustRead(t, target) != "new" {
		t.Fatalf("target: %v, %v", info, err)
	}
	created := filepath.Join(dir, "created.lua")
	if err := WriteFile(created, []byte("new")); err != nil || mustRead(t, created) != "new" {
		t.Fatal(err)
	}
}

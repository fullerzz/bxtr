package store

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestBranchRestoreAndUpdate(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "fixture")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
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
	runGit("init", "--initial-branch=main")
	runGit("config", "user.name", "Fixture")
	runGit("config", "user.email", "fixture@example.invalid")
	runGit("config", "commit.gpgsign", "false")
	commit := func(contents string) {
		t.Helper()
		mustWrite(t, filepath.Join(repo, "plugin.lua"), contents)
		runGit("add", "plugin.lua")
		runGit("commit", "-m", contents)
	}
	commit("first")
	runGit("tag", "-a", "-m", "release", "v1")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+repo+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/owner/repo.git")

	ctx := context.Background()
	pins := func(s Store, ref Ref, old []Pin, update bool) []Pin {
		t.Helper()
		var refresh *Update
		if update {
			refresh = &Update{}
		}
		resolved, err := s.Resolve(ctx, []Ref{ref}, old, refresh)
		if err != nil {
			t.Fatal(err)
		}
		return resolved
	}
	first := Store{Root: filepath.Join(root, "first"), LockPath: filepath.Join(root, "first.lock")}
	ref := Ref{Source: "owner/repo", Kind: "branch", Value: "main"}
	original := pins(first, ref, nil, false)
	if _, err := first.Activate(makeGeneration(t, first, "first loader"), original); err != nil {
		t.Fatal(err)
	}
	lockInfo, err := os.Stat(first.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Activate(makeGeneration(t, first, "unchanged pins"), original); err != nil {
		t.Fatal(err)
	}
	nextLockInfo, err := os.Stat(first.LockPath)
	if err != nil || !os.SameFile(lockInfo, nextLockInfo) || lockInfo.ModTime() != nextLockInfo.ModTime() {
		t.Fatalf("an unchanged sync rewrote the lock: %v", err)
	}
	tag := pins(first, Ref{Source: ref.Source, Kind: "tag", Value: "v1"}, nil, false)
	if tag[0].Commit != original[0].Commit {
		t.Fatal("annotated tag did not resolve to the commit")
	}
	commit("second")
	fresh := Store{Root: filepath.Join(root, "fresh"), LockPath: filepath.Join(root, "fresh.lock")}
	mustWrite(t, fresh.LockPath, mustRead(t, first.LockPath))
	portable, err := fresh.ReadLock()
	if err != nil {
		t.Fatal(err)
	}
	restored := pins(fresh, ref, portable, false)
	checkout, err := fresh.Checkout(ctx, restored[0])
	if err != nil {
		t.Fatal(err)
	}
	if content := mustRead(t, filepath.Join(checkout, "plugin.lua")); content != "first" {
		t.Fatalf("restored %q", content)
	}
	updated := pins(fresh, ref, original, true)
	if updated[0].Commit == original[0].Commit {
		t.Fatal("update restored the old commit")
	}
	checkout, err = fresh.Checkout(ctx, updated[0])
	if err != nil {
		t.Fatal(err)
	}
	if content := mustRead(t, filepath.Join(checkout, "plugin.lua")); content != "second" {
		t.Fatalf("updated to %q", content)
	}
}

func TestActivationRecoveryAndClean(t *testing.T) {
	root := t.TempDir()
	s := Store{Root: filepath.Join(root, "state"), LockPath: filepath.Join(root, "plugins.lock")}
	pin := Pin{Ref{Source: "owner/repo", Kind: "branch", Value: "main"}, strings.Repeat("1", 40)}
	err := s.WithLock(func() error {
		active := makeGeneration(t, s, "old")
		if _, err := s.Activate(active, []Pin{pin}); err != nil {
			return err
		}
		if err := s.FinishActivation(); err != nil {
			return err
		}
		if err := os.MkdirAll(s.checkoutPath(pin), 0o700); err != nil {
			return err
		}
		old := []byte(mustRead(t, s.LockPath))
		candidate := makeGeneration(t, s, "new")
		next := []byte("{\"version\":1,\"plugins\":[]}\n")
		lockPath, err := lockDestination(s.LockPath)
		if err != nil {
			return err
		}
		journal, err := json.Marshal(transaction{Previous: filepath.Base(active), Next: filepath.Base(candidate), LockPath: lockPath, OldLock: old, NewLock: next, Root: s.Root})
		if err != nil {
			return err
		}

		// Interruption after the dotfiles write and before the active rename.
		mustWrite(t, sharedJournal(lockPath), string(journal))
		mustWrite(t, s.LockPath, string(next))
		if err := recoverShared(lockPath, false); err != nil {
			return err
		}
		if mustRead(t, s.LoaderPath()) != "old" || !bytes.Equal([]byte(mustRead(t, s.LockPath)), old) {
			t.Fatal("recovery did not restore the old installation")
		}

		// Interruption after the active rename and before the journal is removed.
		mustWrite(t, sharedJournal(lockPath), string(journal))
		mustWrite(t, filepath.Join(candidate, "pins.json"), string(next))
		mustWrite(t, s.LockPath, string(next))
		if err := s.setGenerationLink("active", filepath.Base(candidate)); err != nil {
			return err
		}
		if err := recoverShared(lockPath, false); err != nil {
			return err
		}
		if mustRead(t, s.LoaderPath()) != "new" || !bytes.Equal([]byte(mustRead(t, s.LockPath)), next) {
			t.Fatal("recovery did not finish the new installation")
		}
		for _, loader := range []string{"failed reload", "plain sync", "another failed reload"} {
			if _, err := s.Activate(makeGeneration(t, s, loader), nil); err != nil {
				return err
			}
		}
		if err := s.Clean(); err != nil {
			return err
		}
		if _, err := os.Stat(s.checkoutPath(pin)); err != nil {
			t.Fatalf("cleanup lost the recovery checkout: %v", err)
		}
		if err := s.FinishActivation(); err != nil {
			return err
		}
		if err := s.Clean(); err != nil {
			return err
		}
		if _, err := os.Stat(s.checkoutPath(pin)); !os.IsNotExist(err) {
			t.Fatal("cleanup kept an unreferenced checkout")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestActivationWithoutConfirmedLiveGeneration(t *testing.T) {
	root := t.TempDir()
	s := Store{Root: filepath.Join(root, "state"), LockPath: filepath.Join(root, "plugins.lock")}
	if err := s.WithLock(func() error {
		first := makeGeneration(t, s, "first")
		if _, err := s.Activate(first, nil); err != nil {
			return err
		}
		if _, err := s.Activate(makeGeneration(t, s, "next"), nil); err != nil {
			return err
		}
		if err := s.Clean(); err != nil {
			return err
		}
		if _, err := os.Stat(first); !os.IsNotExist(err) {
			t.Fatalf("cleanup retained a generation Rex never confirmed: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSharedLockRecoversBeforeAnotherStoreWrites(t *testing.T) {
	root := t.TempDir()
	first := Store{Root: filepath.Join(root, "first"), LockPath: filepath.Join(root, "plugins.lock")}
	second := Store{Root: filepath.Join(root, "second"), LockPath: filepath.Join(root, "alias", "aliased.lock")}
	if err := os.Symlink(".", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("plugins.lock", second.LockPath); err != nil {
		t.Fatal(err)
	}
	lockPath, err := lockDestination(first.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.WithLock(func() error {
		alias, err := lockDestination(second.LockPath)
		if err != nil {
			return err
		}
		file, err := os.OpenFile(alias+".bxtr-lock", os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- The resolved alias is inside the test temporary directory.
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != syscall.EWOULDBLOCK {
			t.Fatalf("a second store can acquire the destination lock: %v", err)
		}
		candidate := makeGeneration(t, first, "interrupted")
		next := []byte("{\"version\":1,\"plugins\":[]}\n")
		journal, err := json.Marshal(transaction{Next: filepath.Base(candidate), LockPath: lockPath, NewLock: next, Root: first.Root})
		if err != nil {
			return err
		}
		mustWrite(t, sharedJournal(lockPath), string(journal))
		mustWrite(t, lockPath, string(next))
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	newPin := Pin{Ref{Source: "owner/repo", Kind: "branch", Value: "main"}, strings.Repeat("1", 40)}
	if err := second.WithLock(func() error {
		if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
			t.Fatalf("second store saw uncommitted pins from first store: %v", err)
		}
		_, err := second.Activate(makeGeneration(t, second, "second"), []Pin{newPin})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := first.WithLock(func() error {
		pins, err := first.ReadLock()
		if err != nil {
			return err
		}
		if len(pins) != 1 || pins[0] != newPin {
			t.Fatalf("first store's journal replaced the second store's committed pins: %v", pins)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSafeFileRejectsEscapingSymlink(t *testing.T) {
	root := t.TempDir()
	checkout := filepath.Join(root, "checkout")
	if err := os.Mkdir(checkout, 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, "outside.lua"), "return {}")
	if err := os.Symlink("../outside.lua", filepath.Join(checkout, "module.lua")); err != nil {
		t.Fatal(err)
	}
	if _, err := SafeFile(checkout, "module.lua"); err == nil {
		t.Fatal("allowed a symlink outside the checkout")
	}
}

func makeGeneration(t *testing.T, s Store, content string) string {
	t.Helper()
	generation, err := s.NewGeneration()
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(generation, "loader.lua"), content)
	return generation
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- The test supplies the fixture path.
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCleanupDuringScript(t *testing.T) {
	s := Store{Root: t.TempDir()}
	err := s.WithScriptLease(func(_ *os.File) error {
		if err := s.WithLock(s.Clean); err == nil || !strings.Contains(err.Error(), "script is running") {
			t.Fatalf("expected clean to preserve the running script, got %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WithLock(s.Clean); err != nil {
		t.Fatal(err)
	}
}

func TestLockRejectsInvalidRevisions(t *testing.T) {
	root := t.TempDir()
	s := Store{Root: filepath.Join(root, "state"), LockPath: filepath.Join(root, "lock")}
	for _, ref := range []Ref{
		{"demo/.git", "branch", "main"},
		{"demo/repo", "unknown", "main"},
		{"demo/repo", "branch", " "},
		{"demo/repo", "tag", "one\ntwo"},
		{"demo/repo", "commit", "short"},
		{"demo/repo", "commit", strings.Repeat("2", 40)},
	} {
		data, err := json.Marshal(lockfile{Version: 1, Plugins: []Pin{{ref, strings.Repeat("1", 40)}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.WithLock(func() error {
			committed, err := s.Activate(makeGeneration(t, s, "invalid"), []Pin{{ref, strings.Repeat("1", 40)}})
			if committed || err == nil {
				t.Errorf("published invalid lock ref %+v", ref)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, s.LockPath, string(data))
		if _, err := s.ReadLock(); err == nil {
			t.Errorf("accepted invalid lock ref %+v", ref)
		}
	}
}

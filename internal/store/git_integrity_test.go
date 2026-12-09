package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckoutVerifiesCachedBytesAndRevision(t *testing.T) {
	for _, test := range []struct {
		name    string
		tamper  func(string, func(...string) string)
		message string
	}{
		{"tracked edit", func(root string, runGit func(...string) string) {
			runGit("update-index", "--assume-unchanged", "plugin.lua")
			mustWrite(t, filepath.Join(root, "plugin.lua"), "changed")
		}, `tracked path "plugin.lua" differs`},
		{"untracked file", func(root string, _ func(...string) string) {
			mustWrite(t, filepath.Join(root, "extra.lua"), "extra")
		}, `untracked path "extra.lua"`},
		{"ignored file", func(root string, _ func(...string) string) {
			mustWrite(t, filepath.Join(root, "ignored.lua"), "extra")
		}, `untracked path "ignored.lua"`},
		{"wrong HEAD", func(_ string, runGit func(...string) string) {
			runGit("commit", "--allow-empty", "-m", "different commit")
		}, "HEAD is "},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			s := Store{Root: t.TempDir()}
			ref := Ref{Source: "owner/repo", Kind: "branch", Value: "main"}
			root := t.TempDir()
			runGit := func(args ...string) string {
				t.Helper()
				out, err := git(ctx, root, args...)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			runGit("init", "--quiet", "--template=")
			runGit("config", "user.name", "Fixture")
			runGit("config", "user.email", "fixture@example.invalid")
			runGit("config", "commit.gpgsign", "false")
			mustWrite(t, filepath.Join(root, "plugin.lua"), "initial")
			mustWrite(t, filepath.Join(root, ".gitignore"), "ignored.lua\n")
			runGit("add", "plugin.lua", ".gitignore")
			runGit("commit", "-m", "initial commit")
			pin := Pin{Ref: ref, Commit: runGit("rev-parse", "HEAD")}
			dest := s.checkoutPath(pin)
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(root, dest); err != nil {
				t.Fatal(err)
			}
			root = dest
			if got, err := s.Checkout(ctx, pin); err != nil || got != dest {
				t.Fatalf("clean Checkout = %q, %v; want %q", got, err, dest)
			}

			test.tamper(root, runGit)
			if got, err := s.Checkout(ctx, pin); got != "" || err == nil ||
				!strings.Contains(err.Error(), test.message) || !strings.Contains(err.Error(), pin.Commit) {
				t.Fatalf("changed Checkout = %q, %v; want integrity diagnostic containing %q and %s", got, err, test.message, pin.Commit)
			}
		})
	}
}

package store

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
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

func TestFetchKeepsCommittedBytesDespiteCheckoutConversions(t *testing.T) {
	// Settings such as core.safecrlf=true reject the fixture's LF notes.txt
	// on add, so ignore the developer's Git configuration.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	ctx := context.Background()
	repo := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		out, err := git(ctx, repo, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	runGit("init", "--quiet", "--template=", "--initial-branch=main")
	runGit("config", "user.name", "Fixture")
	runGit("config", "user.email", "fixture@example.invalid")
	runGit("config", "commit.gpgsign", "false")
	files := map[string]string{
		".gitattributes": "*.png filter=rewrite\n*.txt text eol=crlf\n*.lua ident\n",
		"image.png":      "pointer\n",
		"notes.txt":      "one\ntwo\n",
		"plugin.lua":     "-- $Id$\nreturn {}\n",
	}
	for name, content := range files {
		mustWrite(t, filepath.Join(repo, name), content)
	}
	runGit("add", ".")
	runGit("commit", "--quiet", "-m", "fixture")

	// Like a global git-lfs install, a required smudge filter rewrites
	// matching files on checkout unless Baxter disables it.
	for i, kv := range [][2]string{
		{"url.file://" + repo + ".insteadOf", "https://github.com/owner/repo.git"},
		{"filter.rewrite.smudge", "tr a-z A-Z"},
		{"filter.rewrite.required", "true"},
	} {
		t.Setenv("GIT_CONFIG_COUNT", strconv.Itoa(i+1))
		t.Setenv("GIT_CONFIG_KEY_"+strconv.Itoa(i), kv[0])
		t.Setenv("GIT_CONFIG_VALUE_"+strconv.Itoa(i), kv[1])
	}

	s := Store{Root: t.TempDir()}
	ref := Ref{Source: "owner/repo", Kind: "branch", Value: "main"}
	pins, err := s.Resolve(ctx, []Ref{ref}, nil, false, "")
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := s.Checkout(ctx, pins[0])
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if got := mustRead(t, filepath.Join(checkout, name)); got != content {
			t.Errorf("%s = %q, want committed bytes %q", name, got, content)
		}
	}
}

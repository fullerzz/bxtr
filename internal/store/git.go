package store

import (
	"context"
	"crypto/sha1" // #nosec G505 -- Git SHA-1 object IDs use this exact algorithm.
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Ref describes the revision declared for a GitHub repository.
type Ref struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Value  string `json:"value"`
}

// Pin records the commit corresponding to a declaration.
type Pin struct {
	Ref

	Commit string `json:"commit"`
}

var sourcePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+$`)
var commitPattern = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
var metadataPattern = regexp.MustCompile(`(?i)^\.git(?:[ .]*|~[0-9]+)$`)

func validSource(source string) bool {
	_, repo, _ := strings.Cut(source, "/")
	return sourcePattern.MatchString(source) && repo != "." && repo != ".." && !metadataPattern.MatchString(repo)
}

func (ref Ref) validate() error {
	if !validSource(ref.Source) {
		return fmt.Errorf("invalid GitHub repository %q (expected OWNER/REPO)", ref.Source)
	}
	switch ref.Kind {
	case "commit":
		if !commitPattern.MatchString(ref.Value) {
			return fmt.Errorf("%s: commit must be a full 40-character hash", ref.Source)
		}
	case "branch", "tag":
		if err := exec.Command("git", "check-ref-format", ref.gitRef()).Run(); err != nil { // #nosec G204 -- gitRef prefixes the name with its refs namespace.
			return fmt.Errorf("%s: invalid %s %q: %w", ref.Source, ref.Kind, ref.Value, err)
		}
	default:
		return fmt.Errorf("%s: invalid revision kind %q", ref.Source, ref.Kind)
	}
	return nil
}

func (ref Ref) gitRef() string {
	switch ref.Kind {
	case "branch":
		return "refs/heads/" + ref.Value
	case "tag":
		return "refs/tags/" + ref.Value
	default:
		return strings.ToLower(ref.Value)
	}
}

func (s Store) checkoutPath(pin Pin) string {
	return filepath.Join(s.Root, "checkouts", strings.ToLower(pin.Source), pin.Commit)
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- Callers build Git arguments directly and separate the fetch operands with --.
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
			"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
			"GIT_QUARANTINE_PATH", "GIT_NAMESPACE", "GIT_SHALLOW_FILE", "GIT_TERMINAL_PROMPT":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/usr/bin/false", "GIT_NO_REPLACE_OBJECTS=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, detail)
	}
	return strings.TrimSpace(string(out)), nil
}

func (s Store) fetch(ctx context.Context, ref Ref, revision string) (Pin, error) {
	root := filepath.Join(s.Root, "checkouts")
	if err := os.MkdirAll(root, 0o755); err != nil { // #nosec G301 -- Preserve checkout parent permissions. Fetch staging uses MkdirTemp.
		return Pin{}, err
	}
	stage, err := os.MkdirTemp(root, ".fetch-")
	if err != nil {
		return Pin{}, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	for _, args := range [][]string{
		{"init", "--quiet", "--template="},
		{"-c", "credential.helper=", "-c", "http.extraHeader=", "-c", "core.hooksPath=/dev/null", "fetch", "--quiet", "--depth=1", "--no-tags", "--", "https://github.com/" + ref.Source + ".git", revision},
	} {
		if _, err := git(ctx, stage, args...); err != nil {
			return Pin{}, err
		}
	}
	commit, err := git(ctx, stage, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return Pin{}, err
	}
	if !commitPattern.MatchString(commit) || (commitPattern.MatchString(revision) && commit != revision) {
		return Pin{}, fmt.Errorf("unexpected resolved commit %q", commit)
	}
	pin := Pin{Ref: ref, Commit: commit}
	dest := s.checkoutPath(pin)
	if _, err := os.Lstat(dest); err == nil {
		return pin, verifyCheckout(ctx, dest, pin)
	} else if !os.IsNotExist(err) {
		return Pin{}, err
	}
	if err := disableConversions(stage); err != nil {
		return Pin{}, err
	}
	if _, err := git(ctx, stage, "-c", "core.hooksPath=/dev/null", "-c", "core.autocrlf=false", "checkout", "--quiet", "--detach", commit); err != nil {
		return Pin{}, err
	}
	if err := verifyCheckout(ctx, stage, pin); err != nil {
		return Pin{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil { // #nosec G301 -- Preserve checkout parent permissions. Published checkouts retain the staging mode.
		return Pin{}, err
	}
	if err := os.Rename(stage, dest); err != nil {
		return Pin{}, err
	}
	return pin, nil
}

// disableConversions makes checkout write the committed bytes. The repository's
// .gitattributes can name smudge filters, such as Git LFS, and line-ending or
// ident conversions that rewrite files, so verification would reject them.
// $GIT_DIR/info/attributes takes precedence over every .gitattributes file.
func disableConversions(repo string) error {
	info := filepath.Join(repo, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil { // #nosec G301 -- The directory is inside a private fetch staging directory.
		return err
	}
	attributes := "* -filter -text -crlf -eol -ident -working-tree-encoding\n"
	return os.WriteFile(filepath.Join(info, "attributes"), []byte(attributes), 0o644) // #nosec G306 -- Git metadata within the checkout, which keeps its staging mode.
}

// Resolve snapshots declared refs. A matching lock survives moving branches
// and tags unless explicitly selected for update.
func (s Store) Resolve(ctx context.Context, refs []Ref, old []Pin, update bool, selected string) ([]Pin, error) {
	seen := make(map[string]bool)
	for _, ref := range refs {
		if err := ref.validate(); err != nil {
			return nil, err
		}
		source := strings.ToLower(ref.Source)
		if seen[source] {
			return nil, fmt.Errorf("duplicate source %q", ref.Source)
		}
		seen[source] = true
	}
	if selected != "" && !seen[strings.ToLower(selected)] {
		return nil, fmt.Errorf("source %q is not declared", selected)
	}
	previous := make(map[string]Pin, len(old))
	for _, pin := range old {
		previous[strings.ToLower(pin.Source)] = pin
	}
	pins := make([]Pin, 0, len(refs))
	for _, ref := range refs {
		if ref.Kind == "commit" {
			pins = append(pins, Pin{Ref: ref, Commit: strings.ToLower(ref.Value)})
			continue
		}
		prior := previous[strings.ToLower(ref.Source)]
		explicitUpdate := update && (selected == "" || strings.EqualFold(selected, ref.Source))
		if !explicitUpdate && prior.Kind == ref.Kind && prior.Value == ref.Value {
			pins = append(pins, Pin{Ref: ref, Commit: prior.Commit})
			continue
		}
		pin, err := s.fetch(ctx, ref, ref.gitRef())
		if err != nil {
			return nil, fmt.Errorf("%s %s %q: %w", ref.Source, ref.Kind, ref.Value, err)
		}
		pins = append(pins, pin)
	}
	return pins, nil
}

// Checkout restores the locked commit without consulting the current ref.
func (s Store) Checkout(ctx context.Context, pin Pin) (string, error) {
	if err := validatePin(pin); err != nil {
		return "", err
	}
	path := s.checkoutPath(pin)
	if _, err := os.Lstat(path); err == nil {
		if err := verifyCheckout(ctx, path, pin); err != nil {
			return "", err
		}
		return path, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if _, err := s.fetch(ctx, pin.Ref, pin.Commit); err != nil {
		return "", fmt.Errorf("%s %s %q: locked commit %s is unavailable: %w", pin.Source, pin.Kind, pin.Value, pin.Commit, err)
	}
	return path, nil
}

func verifyCheckout(ctx context.Context, path string, pin Pin) error {
	if err := checkWorktree(ctx, path, pin.Commit); err != nil {
		return fmt.Errorf("%s: checkout for %s at %q failed integrity verification: %w", pin.Source, pin.Commit, path, err)
	}
	return nil
}

func checkWorktree(ctx context.Context, root, commit string) error {
	for _, dir := range []string{root, filepath.Join(root, ".git")} {
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%q must be a directory", dir)
		}
	}
	head, err := git(ctx, root, "--git-dir=.git", "rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	if head != commit {
		return fmt.Errorf("HEAD is %s, expected %s", head, commit)
	}
	tree, err := git(ctx, root, "--git-dir=.git", "ls-tree", "-rtz", commit)
	if err != nil {
		return err
	}
	// Compare directly with the committed tree. Git's index and clean filters
	// can conceal worktree changes, and ignore rules can conceal extra files.
	type object struct{ mode, hash string }
	expected := make(map[string]object)
	for record := range strings.SplitSeq(strings.TrimSuffix(tree, "\x00"), "\x00") {
		if record == "" {
			continue
		}
		header, path, found := strings.Cut(record, "\t")
		fields := strings.Fields(header)
		if !found || len(fields) != 3 || !commitPattern.MatchString(fields[2]) {
			return fmt.Errorf("invalid Git tree record %q", record)
		}
		expected[path] = object{fields[0], fields[2]}
	}
	if err := fs.WalkDir(os.DirFS(root), ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if path == ".git" {
			return fs.SkipDir
		}
		want, found := expected[path]
		if !found {
			return fmt.Errorf("untracked path %q", path)
		}
		delete(expected, path)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		fullPath := filepath.Join(root, filepath.FromSlash(path))
		mode, hash, err := worktreeObject(fullPath, info, want.mode)
		if err != nil {
			return err
		}
		if mode != want.mode || (hash != "" && hash != want.hash) {
			return fmt.Errorf("tracked path %q differs from the committed tree", path)
		}
		return nil
	}); err != nil {
		return err
	}
	for path := range expected {
		return fmt.Errorf("tracked path %q is missing", path)
	}
	return nil
}

func worktreeObject(path string, info fs.FileInfo, expectedMode string) (mode, hash string, err error) {
	digest := sha1.New() // #nosec G401 -- Recompute the SHA-1 object ID recorded by Git.
	switch {
	case info.IsDir():
		if expectedMode == "160000" {
			return "160000", "", nil
		}
		return "040000", "", nil
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			return "", "", err
		}
		_, _ = fmt.Fprintf(digest, "blob %d\x00%s", len(target), target)
		mode = "120000"
	case info.Mode().IsRegular():
		file, err := os.Open(path) // #nosec G304 -- The path comes from walking the checkout and matching a tracked regular file.
		if err != nil {
			return "", "", err
		}
		defer func() { _ = file.Close() }()
		_, _ = fmt.Fprintf(digest, "blob %d\x00", info.Size())
		if _, err := io.Copy(digest, file); err != nil {
			return "", "", err
		}
		mode = "100644"
		if info.Mode().Perm()&0100 != 0 {
			mode = "100755"
		}
	default:
		return "", "", fmt.Errorf("unsupported checkout file type at %q", path)
	}
	return mode, fmt.Sprintf("%x", digest.Sum(nil)), nil
}

// SafeFile resolves an existing regular file within its checkout.
func SafeFile(root, path string) (string, error) {
	if !filepath.IsLocal(path) {
		return "", fmt.Errorf("path %q escapes checkout", path)
	}
	for _, component := range strings.Split(path, string(filepath.Separator)) {
		if metadataPattern.MatchString(component) {
			return "", fmt.Errorf("path %q refers to Git metadata", path)
		}
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, path))
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("path %q resolves outside checkout", path)
	}
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		if metadataPattern.MatchString(component) {
			return "", fmt.Errorf("path %q resolves to Git metadata", path)
		}
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("path %q must be a regular file", path)
	}
	return target, nil
}

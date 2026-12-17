package store

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"bxtr/internal/revision"
)

// Remote lists the branches and tags that a GitHub repository advertises.
type Remote struct {
	// Default names the branch that HEAD points at, if the remote reports it.
	Default  string
	Branches map[string]string
	// Tags maps each tag to its commit. An annotated tag maps to the commit it
	// points at, as a fetch of the tag resolves it.
	Tags map[string]string
}

// ListRemote reads the refs of a repository without fetching its objects.
func ListRemote(ctx context.Context, source string) (Remote, error) {
	if !revision.ValidSource(source) {
		return Remote{}, fmt.Errorf("invalid GitHub repository %q (expected OWNER/REPO)", source)
	}
	// A neutral directory keeps the configuration of a surrounding repository
	// out of the request.
	out, err := git(ctx, os.TempDir(), "-c", "credential.helper=", "-c", "http.extraHeader=", "ls-remote", "--symref", "--",
		"https://github.com/"+source+".git", "HEAD", "refs/heads/*", "refs/tags/*")
	if err != nil {
		return Remote{}, fmt.Errorf("%s: %w", source, err)
	}
	remote := Remote{Branches: map[string]string{}, Tags: map[string]string{}}
	for line := range strings.SplitSeq(out, "\n") {
		value, ref, found := strings.Cut(line, "\t")
		if !found {
			continue
		}
		if branch, ok := strings.CutPrefix(value, "ref: refs/heads/"); ok && ref == "HEAD" {
			remote.Default = branch
			continue
		}
		if !revision.ValidCommit(value) {
			continue
		}
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			remote.Branches[branch] = value
		} else if tag, ok := strings.CutPrefix(ref, "refs/tags/"); ok {
			if peeled, ok := strings.CutSuffix(tag, "^{}"); ok {
				remote.Tags[peeled] = value
			} else if _, seen := remote.Tags[tag]; !seen {
				remote.Tags[tag] = value
			}
		}
	}
	return remote, nil
}

// Commit returns the commit that the remote has for a declared ref, or "".
func (r Remote) Commit(ref Ref) string {
	switch ref.Kind {
	case "branch":
		return r.Branches[ref.Value]
	case "tag":
		return r.Tags[ref.Value]
	}
	return ""
}

// LatestTag returns the tag of the highest stable release, or "".
func (r Remote) LatestTag() string {
	return r.newest("", false, true)
}

// NewerTag returns the tag of the highest release above current, or "". It
// offers a prerelease only to a declaration that already uses one.
func (r Remote) NewerTag(current string) string {
	version := releaseVersion(current)
	if version == "" {
		return ""
	}
	return r.newest(version, semver.Prerelease(version) != "", strings.HasPrefix(current, "v"))
}

func (r Remote) newest(above string, prerelease, prefixed bool) string {
	best, name := above, ""
	for _, tag := range slices.Sorted(maps.Keys(r.Tags)) {
		version := releaseVersion(tag)
		if version == "" || (!prerelease && semver.Prerelease(version) != "") {
			continue
		}
		order := semver.Compare(version, best)
		// 1.2.3 and v1.2.3 can both exist. Keep the spelling already in use.
		if order > 0 || (order == 0 && name != "" && strings.HasPrefix(tag, "v") == prefixed) {
			best, name = version, tag
		}
	}
	return name
}

// releaseVersion returns the canonical version of a MAJOR.MINOR.PATCH tag
// with an optional v prefix, or "". A moving tag such as v1 is not a release.
func releaseVersion(tag string) string {
	version := "v" + strings.TrimPrefix(tag, "v")
	if !semver.IsValid(version) || semver.Canonical(version) != version {
		return ""
	}
	return version
}

// ErrNoCheckout reports a pin whose checkout is not on disk. A checkout that
// is present but damaged is a different error.
var ErrNoCheckout = errors.New("the checkout is not installed")

// Verify checks an installed checkout against its pin without fetching it.
func (s Store) Verify(ctx context.Context, pin Pin) error {
	if err := validatePin(pin); err != nil {
		return err
	}
	path := s.checkoutPath(pin)
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return fmt.Errorf("%s: %w", pin.Source, ErrNoCheckout)
	} else if err != nil {
		return err
	}
	return verifyCheckout(ctx, path, pin)
}

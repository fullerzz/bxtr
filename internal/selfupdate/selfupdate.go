// Package selfupdate replaces a Baxter executable with a GitHub release build.
package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	maxMetadata    = 1 << 20
	maxArchive     = 256 << 20
	requestTimeout = 10 * time.Minute
)

// Updater reads the releases of one GitHub repository.
type Updater struct {
	// Repository is the OWNER/REPO that publishes the releases.
	Repository string
	// API is the GitHub REST API base URL; empty means api.github.com.
	API    string
	Client *http.Client
	// OS and Arch select the release archive; empty means this platform.
	OS, Arch string
}

// Release is a published release and the assets it attaches.
type Release struct {
	// Version is the release tag without its v prefix.
	Version string
	assets  map[string]int64
}

// Signed reports whether the release attaches the attestation bundle that
// the Release workflow adds to every build it signed.
func (r Release) Signed() bool {
	_, found := r.assets["bxtr_"+r.Version+".sigstore.json"]
	return found
}

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// Latest returns the newest release that is neither a draft nor a prerelease.
func (u Updater) Latest(ctx context.Context) (Release, error) {
	body, err := u.get(ctx, "application/vnd.github+json", maxMetadata, "releases", "latest")
	if err != nil {
		return Release{}, err
	}
	var latest struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &latest); err != nil {
		return Release{}, fmt.Errorf("read the latest release of %s: %w", u.Repository, err)
	}
	if !releaseTag.MatchString(latest.Tag) || !semver.IsValid(latest.Tag) {
		return Release{}, fmt.Errorf("latest release of %s has the unexpected tag %q", u.Repository, latest.Tag)
	}
	release := Release{Version: strings.TrimPrefix(latest.Tag, "v"), assets: map[string]int64{}}
	for _, asset := range latest.Assets {
		release.assets[asset.Name] = asset.ID
	}
	return release, nil
}

// Newer reports whether the release version candidate is later than current.
// A build that carries no version, such as "dev", is older than any release.
func Newer(current, candidate string) bool {
	if !semver.IsValid("v" + current) {
		return true
	}
	return semver.Compare("v"+candidate, "v"+current) > 0
}

// Download stages this platform's executable from release in the directory
// of target, so that Replace can rename it into place. It checks the archive
// against the release's checksums and returns the staged path and the SHA-256
// digest of the executable. The caller removes the staged file.
func (u Updater) Download(ctx context.Context, release Release, target string) (staged, digest string, err error) {
	goos, goarch := u.OS, u.Arch
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	name := fmt.Sprintf("bxtr_%s_%s_%s", release.Version, goos, goarch)
	archiveID, found := release.assets[name+".tar.gz"]
	if !found {
		return "", "", fmt.Errorf("release %s has no build for %s/%s", release.Version, goos, goarch)
	}
	sumsID, found := release.assets["checksums.txt"]
	if !found {
		return "", "", fmt.Errorf("release %s has no checksums.txt", release.Version)
	}
	sums, err := u.asset(ctx, sumsID, maxMetadata)
	if err != nil {
		return "", "", err
	}
	archive, err := u.asset(ctx, archiveID, maxArchive)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(archive)
	if want := checksum(sums, name+".tar.gz"); want != hex.EncodeToString(sum[:]) {
		return "", "", fmt.Errorf("%s.tar.gz has SHA-256 %x; checksums.txt lists %q", name, sum, want)
	}
	// Stage last, so an interrupted download leaves nothing beside target.
	file, err := os.CreateTemp(filepath.Dir(target), ".bxtr-update-*")
	if err != nil {
		return "", "", fmt.Errorf("cannot replace %s: %w", target, err)
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			_ = os.Remove(file.Name())
		}
	}()
	hash := sha256.New()
	if err := extract(archive, name+"/bin/bxtr", io.MultiWriter(file, hash)); err != nil {
		return "", "", fmt.Errorf("%s.tar.gz: %w", name, err)
	}
	if err := file.Sync(); err != nil {
		return "", "", err
	}
	return file.Name(), hex.EncodeToString(hash.Sum(nil)), nil
}

// Replace installs the staged executable at target. It first requires the
// staged build to report version, so a build that cannot run here never
// replaces one that can.
func Replace(ctx context.Context, staged, target, version string) error {
	mode := os.FileMode(0o755)
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm() | 0o100
	}
	if err := os.Chmod(staged, mode); err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, staged, "--version").Output() // #nosec G204 -- Run the release build this process staged, with a fixed argument.
	if err != nil {
		return fmt.Errorf("the downloaded build does not run: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != "bxtr "+version {
		return fmt.Errorf("the downloaded build reports %q, expected %q", got, "bxtr "+version)
	}
	// A rename leaves the running process on the old file. Writing in place
	// would change the code under it.
	return os.Rename(staged, target)
}

func checksum(sums []byte, name string) string {
	for line := range strings.Lines(string(sums)) {
		if fields := strings.Fields(line); len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

func extract(archive []byte, name string, dest io.Writer) error {
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	files := tar.NewReader(unzipped)
	for {
		header, err := files.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("the archive has no %s", name)
		}
		if err != nil {
			return err
		}
		if header.Name != name || header.Typeflag != tar.TypeReg {
			continue
		}
		written, err := io.Copy(dest, io.LimitReader(files, maxArchive+1))
		if err == nil && written > maxArchive {
			err = fmt.Errorf("%s is larger than %d bytes", name, maxArchive)
		}
		return err
	}
}

func (u Updater) asset(ctx context.Context, id int64, limit int64) ([]byte, error) {
	return u.get(ctx, "application/octet-stream", limit, "releases", "assets", strconv.FormatInt(id, 10))
}

// get requests a path under the repository. The API redirects an asset to a
// storage host. The client drops the token on that redirect.
func (u Updater) get(ctx context.Context, accept string, limit int64, path ...string) ([]byte, error) {
	api := u.API
	if api == "" {
		api = "https://api.github.com"
	}
	endpoint, err := url.JoinPath(api, append([]string{"repos", u.Repository}, path...)...)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	authorized := false
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := os.Getenv(name); token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
			authorized = true
			break
		}
	}
	client := u.Client
	if client == nil {
		// A stalled connection must not hold the command forever.
		client = &http.Client{Timeout: requestTimeout}
	}
	response, err := client.Do(request) // #nosec G704 -- The request targets the configured GitHub API.
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", endpoint, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", endpoint, err)
	}
	switch {
	case response.StatusCode == http.StatusNotFound && !authorized:
		return nil, fmt.Errorf("%s has no published release that is visible without credentials; for a private repository, set GH_TOKEN or GITHUB_TOKEN", u.Repository)
	case response.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("%s has no published release that this token can read", u.Repository)
	case response.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("fetch %s: %s: %s", endpoint, response.Status, strings.TrimSpace(string(body[:min(len(body), 512)])))
	case int64(len(body)) > limit:
		return nil, fmt.Errorf("fetch %s: the response is larger than %d bytes", endpoint, limit)
	}
	return body, nil
}

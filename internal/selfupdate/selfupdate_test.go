package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const script = "#!/bin/sh\necho 'bxtr 1.2.3'\n"

// release serves a GitHub release whose linux/amd64 archive holds script.
// Each asset can be replaced to model a damaged or incomplete release.
type release struct {
	tag    string
	assets map[string][]byte
	token  string
}

func archive(t *testing.T, name, contents string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	zipped := gzip.NewWriter(&buffer)
	files := tar.NewWriter(zipped)
	for path, body := range map[string]string{name + "/README.md": "readme", name + "/bin/bxtr": contents} {
		if err := files.WriteHeader(&tar.Header{Name: path, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := files.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := files.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func newRelease(t *testing.T) *release {
	t.Helper()
	const name = "bxtr_1.2.3_linux_amd64"
	packed := archive(t, name, script)
	return &release{tag: "v1.2.3", assets: map[string][]byte{
		name + ".tar.gz": packed,
		"checksums.txt":  fmt.Appendf(nil, "%x  bxtr_1.2.3_darwin_arm64.tar.gz\n%x  %s.tar.gz\n", sha256.Sum256(nil), sha256.Sum256(packed), name),
	}}
}

func (r *release) updater(t *testing.T) Updater {
	t.Helper()
	names := make([]string, 0, len(r.assets))
	for name := range r.assets {
		names = append(names, name)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if r.token != "" && req.Header.Get("Authorization") != "Bearer "+r.token {
			http.NotFound(w, req)
			return
		}
		if req.URL.Path == "/repos/owner/bxtr/releases/latest" {
			type asset struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			}
			listed := make([]asset, len(names))
			for i, name := range names {
				listed[i] = asset{i + 1, name}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": r.tag, "assets": listed})
			return
		}
		for i, name := range names {
			if req.URL.Path == fmt.Sprintf("/repos/owner/bxtr/releases/assets/%d", i+1) && req.Header.Get("Accept") == "application/octet-stream" {
				_, _ = w.Write(r.assets[name])
				return
			}
		}
		http.NotFound(w, req)
	}))
	t.Cleanup(server.Close)
	return Updater{Repository: "owner/bxtr", API: server.URL, Client: server.Client(), OS: "linux", Arch: "amd64"}
}

func installed(t *testing.T) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "bxtr")
	if err := os.WriteFile(target, []byte("old"), 0o700); err != nil { // #nosec G306 -- private executable fixture.
		t.Fatal(err)
	}
	return target
}

func TestDownloadAndReplace(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "secret")
	fixture := newRelease(t)
	fixture.token = "secret"
	u := fixture.updater(t)
	latest, err := u.Latest(t.Context())
	if err != nil || latest.Version != "1.2.3" {
		t.Fatalf("Latest = %+v, %v", latest, err)
	}
	target := installed(t)
	staged, digest, err := u.Download(t.Context(), latest, target)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%x", sha256.Sum256([]byte(script))); digest != want {
		t.Fatalf("digest %s, want %s", digest, want)
	}
	if filepath.Dir(staged) != filepath.Dir(target) {
		t.Fatalf("staged %s outside the directory of %s", staged, target)
	}
	if err := Replace(t.Context(), staged, target, "9.9.9"); err == nil || !strings.Contains(err.Error(), `reports "bxtr 1.2.3"`) {
		t.Fatalf("Replace accepted another version: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "old" { // #nosec G304 -- private test path.
		t.Fatalf("a rejected build replaced the target: %q", got)
	}
	if err := Replace(t.Context(), staged, target, "1.2.3"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target) // #nosec G304 -- private test path.
	info, statErr := os.Stat(target)
	if err != nil || statErr != nil || string(got) != script || info.Mode().Perm() != 0o700 {
		t.Fatalf("target %q, %v, %v, %v", got, info, err, statErr)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("staged file remains: %v", err)
	}
}

func TestDownloadRejectsDamagedReleases(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	const name = "bxtr_1.2.3_linux_amd64"
	for _, test := range []struct {
		name    string
		change  func(*release)
		message string
	}{
		{"altered archive", func(r *release) { r.assets[name+".tar.gz"] = archive(t, name, "#!/bin/sh\necho evil\n") }, "checksums.txt lists"},
		{"unlisted archive", func(r *release) { r.assets["checksums.txt"] = nil }, `checksums.txt lists ""`},
		{"no checksums", func(r *release) { delete(r.assets, "checksums.txt") }, "no checksums.txt"},
		{"other platform", func(r *release) { delete(r.assets, name+".tar.gz") }, "no build for linux/amd64"},
		{"no executable", func(r *release) {
			packed := archive(t, "other", script)
			r.assets[name+".tar.gz"] = packed
			r.assets["checksums.txt"] = fmt.Appendf(nil, "%x *%s.tar.gz\n", sha256.Sum256(packed), name)
		}, "has no " + name + "/bin/bxtr"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newRelease(t)
			test.change(fixture)
			u := fixture.updater(t)
			latest, err := u.Latest(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			target := installed(t)
			if _, _, err := u.Download(t.Context(), latest, target); err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("Download = %v; want %q", err, test.message)
			}
			entries, err := os.ReadDir(filepath.Dir(target))
			if err != nil || len(entries) != 1 {
				t.Fatalf("a failed download left files: %v, %v", entries, err)
			}
		})
	}
}

func TestLatestReportsMissingAccessAndTags(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	fixture := newRelease(t)
	fixture.token = "secret"
	if _, err := fixture.updater(t).Latest(t.Context()); err == nil || !strings.Contains(err.Error(), "set GH_TOKEN or GITHUB_TOKEN") {
		t.Fatalf("Latest without a token = %v", err)
	}
	t.Setenv("GH_TOKEN", "other")
	if _, err := fixture.updater(t).Latest(t.Context()); err == nil || !strings.Contains(err.Error(), "this token can read") {
		t.Fatalf("Latest with another token = %v", err)
	}
	for _, tag := range []string{"1.2.3", "v1.2", "nightly", "v1.2.3/../x"} {
		fixture := newRelease(t)
		fixture.tag = tag
		if _, err := fixture.updater(t).Latest(t.Context()); err == nil || !strings.Contains(err.Error(), "unexpected tag") {
			t.Errorf("Latest accepted the tag %q: %v", tag, err)
		}
	}
}

// GitHub redirects an asset to a storage host that must not see the token.
func TestAssetRedirectDropsToken(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret")
	received := "unset"
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("asset"))
	}))
	t.Cleanup(storage.Close)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.NotFound(w, r)
			return
		}
		// The same server under another host name stands in for another host.
		http.Redirect(w, r, strings.Replace(storage.URL, "127.0.0.1", "localhost", 1)+"/blob", http.StatusFound)
	}))
	t.Cleanup(api.Close)
	body, err := Updater{Repository: "owner/bxtr", API: api.URL}.asset(t.Context(), 7, maxMetadata)
	if err != nil || string(body) != "asset" {
		t.Fatalf("asset = %q, %v", body, err)
	}
	if received != "" {
		t.Fatalf("the storage host received the header %q", received)
	}
}

func TestNewer(t *testing.T) {
	for _, test := range []struct {
		current, candidate string
		want               bool
	}{
		{"0.1.0", "0.2.0", true},
		{"0.2.0", "0.2.0", false},
		{"0.10.0", "0.9.0", false},
		{"dev", "0.1.0", true},
		// Go stamps a build from a checkout with a pseudo-version.
		{"0.1.1-0.20261212222805-386d4f888f38", "0.1.0", false},
		{"0.1.1-0.20261212222805-386d4f888f38+dirty", "0.1.1", true},
		{"1.0.0-rc.1", "1.0.0", true},
	} {
		if got := Newer(test.current, test.candidate); got != test.want {
			t.Errorf("Newer(%q, %q) = %v", test.current, test.candidate, got)
		}
	}
}

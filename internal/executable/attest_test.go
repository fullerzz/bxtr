package executable

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"
)

// The fixture is GitHub's attestation for bin/rex-sesh in the v0.2.0
// linux/amd64 archive of fullerzz/rex-plugin-sesh.
const (
	fixtureDigest = "4504128c6e639757a3eeb1b653bcf1ba48703f957fc0d46d907232f0b6207447"
	fixtureSpec   = "github:fullerzz/rex-plugin-sesh@0.2.0"
	fixtureSigner = "fullerzz/rex-plugin-sesh/.github/workflows/release.yml"
)

// With anyPath, the server answers every request with the fixture, as an
// attacker that controls the response could.
func fixtureAttestations(t *testing.T, anyPath bool) (Attestations, *int) {
	t.Helper()
	body, err := os.ReadFile("testdata/rex-sesh-0.2.0-linux-amd64.json")
	if err != nil {
		t.Fatal(err)
	}
	trusted, err := os.ReadFile("testdata/trusted_root.json")
	if err != nil {
		t.Fatal(err)
	}
	requests := new(int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests++
		if !anyPath && r.URL.Path != "/repos/fullerzz/rex-plugin-sesh/attestations/sha256:"+fixtureDigest {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return Attestations{
		Dir:    t.TempDir(),
		API:    server.URL,
		Client: server.Client(),
		TrustedRoot: func(context.Context) (*root.TrustedRoot, error) {
			return root.NewTrustedRootFromJSON(trusted)
		},
	}, requests
}

func TestVerifyDigestAcceptsReleaseProvenance(t *testing.T) {
	a, _ := fixtureAttestations(t, false)
	want, err := attestedRelease(fixtureSpec, fixtureSigner)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.verifyDigest(t.Context(), fixtureDigest, want); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyDigestByDeclaration(t *testing.T) {
	a, _ := fixtureAttestations(t, false)
	if err := a.VerifyDigest(t.Context(), fixtureDigest, fixtureSpec, fixtureSigner); err != nil {
		t.Fatal(err)
	}
	if err := a.VerifyDigest(t.Context(), strings.Repeat("0", 64), fixtureSpec, fixtureSigner); !errors.Is(err, ErrNoAttestation) {
		t.Fatalf("VerifyDigest of an unattested digest = %v", err)
	}
	if err := a.VerifyDigest(t.Context(), fixtureDigest, "rex-sesh@0.2.0", fixtureSigner); err == nil || errors.Is(err, ErrNoAttestation) {
		t.Fatalf("VerifyDigest accepted a spec without a repository: %v", err)
	}
}

func TestVerifyDigestRejectsMismatchedPolicy(t *testing.T) {
	for _, test := range []struct{ name, spec, signer, message string }{
		{"other workflow", fixtureSpec, "fullerzz/rex-plugin-sesh/.github/workflows/test.yml", "no attestation from"},
		{"other release", "github:fullerzz/rex-plugin-sesh@0.1.0", fixtureSigner, "no attestation from"},
		{"other signer repository", fixtureSpec, "fullerzz/other/.github/workflows/release.yml", "no attestation from"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, _ := fixtureAttestations(t, false)
			want, err := attestedRelease(test.spec, test.signer)
			if err != nil {
				t.Fatal(err)
			}
			err = a.verifyDigest(t.Context(), fixtureDigest, want)
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("verifyDigest error = %v; want %q", err, test.message)
			}
		})
	}
}

func TestVerifyReleaseRequiresOneRefForWorkflowAndSource(t *testing.T) {
	// The fixture's workflow and source are both at refs/tags/v0.2.0.
	for _, test := range []struct {
		name    string
		ref     provenanceRef
		message string
	}{
		// A reusable workflow at the release tag could build another ref of the
		// source repository; the signer ref alone must not pass.
		{"source from a branch", provenanceRef{"refs/tags/v0.2.0", "refs/heads/main"}, "expected SourceRepositoryRef"},
		{"source from the other tag spelling", provenanceRef{"refs/tags/v0.2.0", "refs/tags/0.2.0"}, "expected SourceRepositoryRef"},
		{"workflow from the other tag spelling", provenanceRef{"refs/tags/0.2.0", "refs/tags/v0.2.0"}, "expected SAN"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, _ := fixtureAttestations(t, false)
			want, err := attestedRelease(fixtureSpec, fixtureSigner)
			if err != nil {
				t.Fatal(err)
			}
			err = a.verifyRelease(t.Context(), fixtureDigest, want, []provenanceRef{test.ref})
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("verifyRelease error = %v; want %q", err, test.message)
			}
		})
	}
}

func TestReleaseRefsNeverMixTagSpellings(t *testing.T) {
	got := releaseRefs("1.2.3")
	want := []provenanceRef{
		{"refs/tags/1.2.3", "refs/tags/1.2.3"},
		{"refs/tags/v1.2.3", "refs/tags/v1.2.3"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("releaseRefs = %v; want %v", got, want)
	}
}

func TestVerifyDigestFollowsAttestationPages(t *testing.T) {
	a, _ := fixtureAttestations(t, false)
	body, err := os.ReadFile("testdata/rex-sesh-0.2.0-linux-amd64.json")
	if err != nil {
		t.Fatal(err)
	}
	var cursors []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cursor := r.URL.Query().Get("after")
		cursors = append(cursors, cursor)
		if got := r.URL.Query().Get("predicate_type"); got != "provenance" {
			t.Errorf("predicate_type = %q; want only provenance bundles", got)
		}
		if cursor == "" {
			// The token must not follow the link to another address.
			w.Header().Add("Link", `<https://docs.github.com/versions>; rel="deprecation"`)
			w.Header().Add("Link", `<https://elsewhere.example/attestations?after=page-2>; rel="next", <https://elsewhere.example/attestations?before=page-0>; rel="prev"`)
			_, _ = w.Write([]byte(`{"attestations":[]}`))
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	a.API, a.Client = server.URL, server.Client()
	want, err := attestedRelease(fixtureSpec, fixtureSigner)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.verifyDigest(t.Context(), fixtureDigest, want); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cursors, []string{"", "page-2"}) {
		t.Fatalf("requested cursors %q; want the first page, then page-2", cursors)
	}
}

func TestVerifyDigestRejectsOtherSourceRepository(t *testing.T) {
	a, _ := fixtureAttestations(t, true)
	want, err := attestedRelease(fixtureSpec, fixtureSigner)
	if err != nil {
		t.Fatal(err)
	}
	want.Repository = "someone/rex-plugin-sesh"
	err = a.verifyDigest(t.Context(), fixtureDigest, want)
	if err == nil || !strings.Contains(err.Error(), "expected SourceRepositoryURI") {
		t.Fatalf("verifyDigest error = %v; want a source repository mismatch", err)
	}
}

func TestVerifyDigestRejectsOtherArtifact(t *testing.T) {
	a, _ := fixtureAttestations(t, true)
	want, err := attestedRelease(fixtureSpec, fixtureSigner)
	if err != nil {
		t.Fatal(err)
	}
	other := strings.Repeat("0", 64)
	err = a.verifyDigest(t.Context(), other, want)
	if err == nil || !strings.Contains(err.Error(), "artifact digest does not match") {
		t.Fatalf("verifyDigest error = %v; want a digest mismatch", err)
	}
}

func TestVerifyRejectsUnattestedExecutable(t *testing.T) {
	a, requests := fixtureAttestations(t, false)
	binary := filepath.Join(t.TempDir(), "rex-sesh")
	if err := os.WriteFile(binary, []byte("unsigned"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := a.Verify(t.Context(), binary, fixtureSpec, fixtureSigner)
	if err == nil || !strings.Contains(err.Error(), "publishes no attestation") {
		t.Fatalf("Verify error = %v", err)
	}
	if *requests != 1 {
		t.Fatalf("requests = %d; want 1", *requests)
	}
	if entries, _ := os.ReadDir(filepath.Join(a.Dir, "verified")); len(entries) != 0 {
		t.Fatalf("Verify recorded a failed executable: %v", entries)
	}
	if entries, _ := os.ReadDir(filepath.Join(a.Dir, "bin")); len(entries) != 0 {
		t.Fatalf("Verify kept a copy of a failed executable: %v", entries)
	}
}

func TestVerifyReusesRecordOnlyForTheSamePolicy(t *testing.T) {
	a, requests := fixtureAttestations(t, false)
	binary := filepath.Join(t.TempDir(), "rex-sesh")
	if err := os.WriteFile(binary, []byte("verified earlier"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err := fileDigest(binary)
	if err != nil {
		t.Fatal(err)
	}
	want, err := attestedRelease(fixtureSpec, fixtureSigner)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeRecord(a.recordPath(digest, want), want); err != nil {
		t.Fatal(err)
	}
	verified, err := a.Verify(t.Context(), binary, fixtureSpec, fixtureSigner)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(a.Dir, "bin", digest, "rex-sesh"); verified != want {
		t.Fatalf("Verify = %q; want Baxter's copy %q", verified, want)
	}
	if *requests != 0 {
		t.Fatalf("Verify fetched attestations for a recorded digest")
	}
	if _, err := a.Verify(t.Context(), binary, "github:fullerzz/rex-plugin-sesh@0.3.0", fixtureSigner); err == nil {
		t.Fatal("Verify reused a record for another release")
	}
	if *requests != 1 {
		t.Fatalf("requests = %d; want 1", *requests)
	}
	// Changed bytes have a new digest and need a new attestation.
	if err := os.WriteFile(binary, []byte("replaced"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Verify(t.Context(), binary, fixtureSpec, fixtureSigner); err == nil {
		t.Fatal("Verify accepted replaced bytes")
	}
	// Rex keeps running the copy that was verified.
	if got, err := os.ReadFile(verified); err != nil || string(got) != "verified earlier" { // #nosec G304 -- Verify returned a path under the test directory.
		t.Fatalf("verified copy = %q, %v", got, err)
	}
	if info, err := os.Stat(verified); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("verified copy is not executable: %v, %v", info, err)
	}
}

func TestVerifyKeepsARecordForEachPolicy(t *testing.T) {
	a, requests := fixtureAttestations(t, false)
	binary := filepath.Join(t.TempDir(), "rex-sesh")
	if err := os.WriteFile(binary, []byte("same bytes in two releases"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err := fileDigest(binary)
	if err != nil {
		t.Fatal(err)
	}
	specs := []string{fixtureSpec, "github:fullerzz/rex-plugin-sesh@0.3.0"}
	for _, spec := range specs {
		want, err := attestedRelease(spec, fixtureSigner)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeRecord(a.recordPath(digest, want), want); err != nil {
			t.Fatal(err)
		}
	}
	for _, spec := range specs {
		if _, err := a.Verify(t.Context(), binary, spec, fixtureSigner); err != nil {
			t.Fatalf("Verify(%s): %v", spec, err)
		}
	}
	if *requests != 0 {
		t.Fatalf("requests = %d; want both policies answered from their records", *requests)
	}
}

func TestAttestedReleaseRequiresExactGitHubRelease(t *testing.T) {
	for _, test := range []struct{ spec, signer, message string }{
		{Active, fixtureSigner, "github:OWNER/REPO@exact-version"},
		{"aqua:fullerzz/rex-plugin-sesh@0.2.0", fixtureSigner, "github:OWNER/REPO@exact-version"},
		{"github:fullerzz/rex-plugin-sesh@latest", fixtureSigner, "exact release version"},
		{fixtureSpec, "fullerzz/rex-plugin-sesh/release.yml", "OWNER/REPO/.github/workflows/FILE.yml"},
		{fixtureSpec, "../x/.github/workflows/release.yml", "OWNER/REPO/.github/workflows/FILE.yml"},
	} {
		if _, err := attestedRelease(test.spec, test.signer); err == nil || !strings.Contains(err.Error(), test.message) {
			t.Errorf("attestedRelease(%q, %q) error = %v; want %q", test.spec, test.signer, err, test.message)
		}
	}
	got, err := attestedRelease("github:fullerzz/rex-plugin-sesh[attestations_since=0.2.0]@0.2.0", fixtureSigner)
	if err != nil || got.Repository != "fullerzz/rex-plugin-sesh" || got.Version != "0.2.0" {
		t.Fatalf("attestedRelease with mise options = %+v, %v", got, err)
	}
}

func TestAttestationRejectsInvalidRepository(t *testing.T) {
	if ValidSigner("demo/.git/.github/workflows/build.yml") {
		t.Fatal("accepted Git metadata as a signer repository")
	}
	if _, err := attestedRelease("github:demo/.git@1.0.0", "demo/repo/.github/workflows/build.yml"); err == nil {
		t.Fatal("accepted Git metadata as an attested repository")
	}
}

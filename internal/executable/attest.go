package executable

import (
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
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/fulcio/certificate"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"

	"bxtr/internal/revision"
)

const (
	githubIssuer   = "https://token.actions.githubusercontent.com"
	slsaProvenance = "https://slsa.dev/provenance/v1"
	maxResponse    = 16 << 20
	// maxPages bounds how far Verify follows GitHub's attestation pages.
	maxPages = 50
)

var (
	signerPattern    = regexp.MustCompile(`^[A-Za-z0-9_.-]+\.ya?ml$`)
	githubSpecPrefix = regexp.MustCompile(`^github:([^@\[]+)(\[[^\]]*\])?@`)
)

// ErrNoAttestation reports a repository that publishes no attestation for an
// executable. A failed verification of an attestation it does publish is a
// different error.
var ErrNoAttestation = errors.New("the repository publishes no attestation for this executable")

// ValidSigner accepts a GitHub Actions workflow path, as gh attestation verify
// takes for --signer-workflow.
func ValidSigner(signer string) bool {
	repo, file, ok := strings.Cut(signer, "/.github/workflows/")
	return ok && revision.ValidSource(repo) && signerPattern.MatchString(file)
}

// Attestations verifies executables against GitHub artifact attestations and
// remembers the digests that passed, so a sync only rehashes them.
type Attestations struct {
	// Dir holds verified digests and the Sigstore TUF cache.
	Dir string
	// API is the GitHub REST API base URL; empty means api.github.com.
	API    string
	Client *http.Client
	// TrustedRoot defaults to the Sigstore public-good root, fetched over TUF.
	TrustedRoot func(context.Context) (*root.TrustedRoot, error)
}

type verifiedRecord struct {
	Repository string `json:"repository"`
	Version    string `json:"version"`
	Signer     string `json:"signer"`
}

// Verify requires the executable at binary to carry build provenance that
// signer produced for the release that spec names. It returns a private copy
// of the verified bytes, so a later change to binary cannot reach Rex.
func (a Attestations) Verify(ctx context.Context, binary, spec, signer string) (string, error) {
	want, err := attestedRelease(spec, signer)
	if err != nil {
		return "", err
	}
	staged, digest, err := a.stage(binary)
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(staged) }()
	record := a.recordPath(digest, want)
	cached, err := os.ReadFile(record) // #nosec G304 -- digest is a hex SHA-256 under Baxter's data directory.
	var got verifiedRecord
	switch {
	case err == nil && json.Unmarshal(cached, &got) == nil && got == want:
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return "", err
	default:
		if err := a.verifyDigest(ctx, digest, want); err != nil {
			return "", fmt.Errorf("verify %s (sha256:%s): %w", binary, digest, err)
		}
		if err := writeRecord(record, want); err != nil {
			return "", err
		}
	}
	return a.install(staged, digest, filepath.Base(binary))
}

// recordPath names the record of one policy for digest. Declarations that share
// bytes under different releases or signers each keep their own record.
func (a Attestations) recordPath(digest string, want verifiedRecord) string {
	policy := sha256.Sum256([]byte(want.Repository + "\n" + want.Version + "\n" + want.Signer))
	return filepath.Join(a.Dir, "verified", digest, hex.EncodeToString(policy[:])+".json")
}

// stage copies binary into Baxter's data directory and hashes the copy.
func (a Attestations) stage(binary string) (string, string, error) {
	source, err := os.Open(binary) // #nosec G304 -- mise resolved this executable for the declared tool.
	if err != nil {
		return "", "", err
	}
	defer func() { _ = source.Close() }()
	dir := filepath.Join(a.Dir, "bin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", "", err
	}
	staged, err := os.CreateTemp(dir, ".staged-*")
	if err != nil {
		return "", "", err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(staged, hash), source)
	err = errors.Join(err, staged.Chmod(0500), staged.Close())
	if err != nil {
		_ = os.Remove(staged.Name())
		return "", "", fmt.Errorf("copy %s: %w", binary, err)
	}
	return staged.Name(), hex.EncodeToString(hash.Sum(nil)), nil
}

// install moves the verified copy to a path named by its digest. An existing
// copy stays only while its bytes still match.
func (a Attestations) install(staged, digest, name string) (string, error) {
	dir := filepath.Join(a.Dir, "bin", digest)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	target := filepath.Join(dir, name)
	if existing, err := fileDigest(target); err == nil && existing == digest {
		return target, nil
	}
	if err := os.Rename(staged, target); err != nil {
		return "", err
	}
	return target, nil
}

func attestedRelease(spec, signer string) (verifiedRecord, error) {
	if !ValidSigner(signer) {
		return verifiedRecord{}, fmt.Errorf("signer %q must be OWNER/REPO/.github/workflows/FILE.yml", signer)
	}
	match := githubSpecPrefix.FindStringSubmatch(spec)
	if match == nil || !revision.ValidSource(match[1]) {
		return verifiedRecord{}, fmt.Errorf("attested tool spec %q must use github:OWNER/REPO@exact-version", spec)
	}
	version, err := validateSpec("attested", spec)
	if err != nil {
		return verifiedRecord{}, err
	}
	return verifiedRecord{Repository: match[1], Version: version, Signer: signer}, nil
}

func fileDigest(path string) (string, error) {
	file, err := os.Open(path) // #nosec G304 -- mise resolved this executable for the declared tool.
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// VerifyDigest requires build provenance from signer for the SHA-256 digest of
// an executable in the release that spec names. It keeps no record and no copy.
func (a Attestations) VerifyDigest(ctx context.Context, digest, spec, signer string) error {
	want, err := attestedRelease(spec, signer)
	if err != nil {
		return err
	}
	return a.verifyDigest(ctx, digest, want)
}

func (a Attestations) verifyDigest(ctx context.Context, digest string, want verifiedRecord) error {
	return a.verifyRelease(ctx, digest, want, releaseRefs(want.Version))
}

// provenanceRef is the Git ref the signing workflow ran at and the ref of the
// source it built.
type provenanceRef struct{ signer, source string }

// releaseRefs lists the tags a release of version may have, with or without a
// v prefix. The two spellings are distinct tags that can point at different
// commits, so the workflow and the source must share one of them.
func releaseRefs(version string) []provenanceRef {
	refs := make([]provenanceRef, 0, 2)
	for _, tag := range []string{version, "v" + version} {
		refs = append(refs, provenanceRef{signer: "refs/tags/" + tag, source: "refs/tags/" + tag})
	}
	return refs
}

// verifyRelease requires provenance that matches one of refs in both its
// signing workflow and its source. A reusable workflow at a release tag can
// build a branch, so the certificate's source ref is checked as well.
func (a Attestations) verifyRelease(ctx context.Context, digest string, want verifiedRecord, refs []provenanceRef) error {
	trusted, err := a.trustedRoot(ctx)
	if err != nil {
		return fmt.Errorf("load Sigstore trusted root: %w", err)
	}
	verifier, err := verify.NewVerifier(trusted,
		verify.WithSignedCertificateTimestamps(1),
		verify.WithTransparencyLog(1),
		verify.WithObserverTimestamps(1))
	if err != nil {
		return err
	}
	issuer, err := verify.NewIssuerMatcher(githubIssuer, "")
	if err != nil {
		return err
	}
	options := make([]verify.PolicyOption, 0, len(refs))
	for _, ref := range refs {
		san, err := verify.NewSANMatcher("https://github.com/"+want.Signer+"@"+ref.signer, "")
		if err != nil {
			return err
		}
		identity, err := verify.NewCertificateIdentity(san, issuer, certificate.Extensions{
			SourceRepositoryURI: "https://github.com/" + want.Repository,
			SourceRepositoryRef: ref.source,
		})
		if err != nil {
			return err
		}
		options = append(options, verify.WithCertificateIdentity(identity))
	}
	raw, err := hex.DecodeString(digest)
	if err != nil {
		return err
	}
	policy := verify.NewPolicy(verify.WithArtifactDigest("sha256", raw), options...)
	var failures []error
	// GitHub pages its attestations, and the one that matches can be on any page.
	cursor := ""
	for range maxPages {
		bundles, next, err := a.fetch(ctx, want.Repository, digest, cursor)
		if err != nil {
			return err
		}
		for _, b := range bundles {
			result, err := verifier.Verify(b, policy)
			if err == nil && (result.Statement == nil || result.Statement.GetPredicateType() != slsaProvenance) {
				err = fmt.Errorf("attestation predicate is not %s", slsaProvenance)
			}
			if err == nil {
				return nil
			}
			failures = append(failures, err)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if len(failures) == 0 {
		return fmt.Errorf("%s: %w", want.Repository, ErrNoAttestation)
	}
	return fmt.Errorf("no attestation from %s for release %s verified: %w", want.Signer, want.Version, errors.Join(failures...))
}

// fetch reads one page of the attestations for digest. It returns the cursor
// of the next page, or "" after the last one.
func (a Attestations) fetch(ctx context.Context, repository, digest, cursor string) ([]*bundle.Bundle, string, error) {
	api := a.API
	if api == "" {
		api = "https://api.github.com"
	}
	endpoint, err := url.JoinPath(api, "repos", repository, "attestations", "sha256:"+digest)
	if err != nil {
		return nil, "", err
	}
	// Provenance bundles are small. Other predicates, such as an SBOM, can be
	// megabytes each and would push a page past maxResponse.
	query := url.Values{"predicate_type": {"provenance"}, "per_page": {"30"}}
	if cursor != "" {
		query.Set("after", cursor)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return nil, "", err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := os.Getenv(name); token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
			break
		}
	}
	client := a.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request) // #nosec G704 -- The request targets the configured GitHub API.
	if err != nil {
		return nil, "", fmt.Errorf("fetch attestations: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse))
	if err != nil {
		return nil, "", fmt.Errorf("fetch attestations: %w", err)
	}
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, "", fmt.Errorf("%s: %w", repository, ErrNoAttestation)
	default:
		return nil, "", fmt.Errorf("fetch attestations from %s: %s: %s", endpoint, response.Status, strings.TrimSpace(string(body)))
	}
	var page struct {
		Attestations []struct {
			Bundle json.RawMessage `json:"bundle"`
		} `json:"attestations"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, "", fmt.Errorf("read attestations: %w", err)
	}
	bundles := make([]*bundle.Bundle, 0, len(page.Attestations))
	for _, item := range page.Attestations {
		if len(item.Bundle) == 0 || string(item.Bundle) == "null" {
			continue
		}
		var b bundle.Bundle
		if err := b.UnmarshalJSON(item.Bundle); err != nil {
			return nil, "", fmt.Errorf("read attestation bundle: %w", err)
		}
		bundles = append(bundles, &b)
	}
	return bundles, nextCursor(response.Header), nil
}

// nextCursor reads the cursor of the next page from a Link header. Only the
// cursor is used, so the token never follows a link to another address.
func nextCursor(header http.Header) string {
	for _, value := range header.Values("Link") {
		for link := range strings.SplitSeq(value, ",") {
			target, params, found := strings.Cut(link, ";")
			if !found || !strings.Contains(params, `rel="next"`) {
				continue
			}
			next, err := url.Parse(strings.Trim(strings.TrimSpace(target), "<>"))
			if err != nil {
				continue
			}
			return next.Query().Get("after")
		}
	}
	return ""
}

func (a Attestations) trustedRoot(ctx context.Context) (*root.TrustedRoot, error) {
	if a.TrustedRoot != nil {
		return a.TrustedRoot(ctx)
	}
	options := tuf.DefaultOptions().WithContext(ctx).WithCachePath(filepath.Join(a.Dir, "tuf"))
	return root.FetchTrustedRootWithOptions(options)
}

func writeRecord(path string, record verifiedRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".verified-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

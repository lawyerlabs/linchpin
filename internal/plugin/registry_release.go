package plugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// errInvalidReleaseManifest is returned when a release manifest fails validation.
var errInvalidReleaseManifest = errors.New("invalid registry release manifest")

// errInvalidReleaseEntry is returned when a release entry fails validation.
var errInvalidReleaseEntry = errors.New("invalid registry release entry")

// errInvalidArtifactSHA256 is returned when an artifact SHA-256 digest is malformed.
var errInvalidArtifactSHA256 = errors.New("invalid artifact sha256 digest")

// errUntrustedRelease is returned when strict install finds no single trusted, verified release for a repository.
var errUntrustedRelease = errors.New("no trusted verified registry release for repository")

// errReleaseHostUnsatisfied is returned when the host or an installed dependency is too old for a release.
var errReleaseHostUnsatisfied = errors.New("release host or dependency requirement not met")

// errUnverifiedArtifact is returned when an artifact cannot be matched to its release.
var errUnverifiedArtifact = errors.New("release artifact is not verified")

// errInvalidArtifactContent is returned when bytes handed to the verifier are missing.
var errInvalidArtifactContent = errors.New("artifact content is empty")

// isLowerHex reports whether s is exactly n lowercase hex characters.
// Lowercase only: pinned digests are compared as strings, so one canonical form.
func isLowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// isCanonicalCommitSHA accepts a full git object id: SHA-1 (40) or SHA-256 (64).
// All-zero ids are placeholders, not commits, so they are rejected.
func isCanonicalCommitSHA(s string) bool {
	return (isLowerHex(s, 40) || isLowerHex(s, 64)) && strings.Trim(s, "0") != ""
}

// isValidArtifactSHA256 validates a SHA-256 digest (64 lowercase hex chars).
func isValidArtifactSHA256(digest string) bool {
	return isLowerHex(digest, 64)
}

// validateArtifactURL permits only canonical GitHub/GitLab release-asset URLs.
func validateArtifactURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: artifact_url must be an https release asset URL without userinfo", errInvalidReleaseEntry)
	}
	path := strings.Trim(u.EscapedPath(), "/")
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("%w: artifact_url has invalid release asset path", errInvalidReleaseEntry)
		}
	}
	// GitHub: owner/repo/releases/download/<tag>/<file>
	github := strings.EqualFold(u.Hostname(), "github.com") && len(parts) >= 6 &&
		parts[2] == "releases" && parts[3] == "download"
	// GitLab: group/.../repo/-/releases/<tag>/downloads/<file>
	n := len(parts)
	gitlab := strings.EqualFold(u.Hostname(), "gitlab.com") && n >= 7 &&
		parts[n-5] == "-" && parts[n-4] == "releases" && parts[n-2] == "downloads"
	if !github && !gitlab {
		return fmt.Errorf("%w: artifact_url must be a GitHub or GitLab release asset", errInvalidReleaseEntry)
	}
	return nil
}

// validateReleaseManifestPath requires a normalized plugin-relative path.
func validateReleaseManifestPath(p string) error {
	if err := validateManifestRelativePath("manifest_path", p, false); err != nil {
		return fmt.Errorf("%w: %v", errInvalidReleaseEntry, err)
	}
	if filepath.Clean(p) != p {
		return fmt.Errorf("%w: manifest_path must be normalized", errInvalidReleaseEntry)
	}
	return nil
}

// parseReleaseManifest parses and validates a registry release manifest.
// Strict: unknown fields and additional YAML documents are rejected.
func parseReleaseManifest(data []byte) (*ReleaseManifest, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: empty manifest", errInvalidReleaseManifest)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var manifest ReleaseManifest
	if err := dec.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("%w: %v", errInvalidReleaseManifest, err)
	}
	var extra yaml.Node
	switch err := dec.Decode(&extra); {
	case errors.Is(err, io.EOF):
	case err != nil:
		return nil, fmt.Errorf("%w: %v", errInvalidReleaseManifest, err)
	default:
		return nil, fmt.Errorf("%w: manifest must contain exactly one YAML document", errInvalidReleaseManifest)
	}
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	return &manifest, nil
}

// Validate checks every release entry, rejects duplicate name@version pairs,
// and allows at most one is_latest release per plugin name.
func (m *ReleaseManifest) Validate() error {
	if len(m.Releases) == 0 {
		return fmt.Errorf("%w: release manifest has no releases", errInvalidReleaseManifest)
	}
	seen := make(map[string]struct{}, len(m.Releases))
	latest := make(map[string]string, len(m.Releases))
	for i := range m.Releases {
		release := &m.Releases[i]
		if err := release.Validate(); err != nil {
			return err
		}
		key := release.Name + "@" + release.Version
		if _, ok := seen[key]; ok {
			return fmt.Errorf("%w: duplicate release %s", errInvalidReleaseManifest, key)
		}
		seen[key] = struct{}{}
		if release.IsLatest {
			if prev, ok := latest[release.Name]; ok {
				return fmt.Errorf("%w: multiple latest releases for %s (%s, %s)", errInvalidReleaseManifest, release.Name, prev, release.Version)
			}
			latest[release.Name] = release.Version
		}
	}
	return nil
}

// Validate checks a single release entry. Every field needed for immutable
// pinning is required: name, semver, full commit sha, artifact sha256,
// https artifact_url, and a normalized manifest_path.
func (r *RegistryRelease) Validate() error {
	if r.Name == "" || r.Version == "" {
		return fmt.Errorf("%w: name and version are required", errInvalidReleaseEntry)
	}
	if !isValidPluginName(r.Name) {
		return fmt.Errorf("%w: invalid plugin name %q", errInvalidReleaseEntry, r.Name)
	}
	if !isValidSemver(r.Version) {
		return fmt.Errorf("%w: invalid semver version %q", errInvalidReleaseEntry, r.Version)
	}
	if !isCanonicalCommitSHA(r.CommitSHA) {
		return fmt.Errorf("%w: commit_sha must be a full lowercase git commit id, got %q", errInvalidReleaseEntry, r.CommitSHA)
	}
	if r.CommitDigest != "" && r.CommitDigest != r.CommitSHA {
		return fmt.Errorf("%w: commit_digest %q must equal commit_sha %q", errInvalidReleaseEntry, r.CommitDigest, r.CommitSHA)
	}
	if !isValidArtifactSHA256(r.ArtifactSHA256) {
		return fmt.Errorf("%w: artifact_sha256 must be 64 lowercase hex chars, got %q", errInvalidReleaseEntry, r.ArtifactSHA256)
	}
	if err := validateArtifactURL(r.ArtifactURL); err != nil {
		return err
	}
	if r.MinAppVersion != "" && !isValidSemver(r.MinAppVersion) {
		return fmt.Errorf("%w: min_app_version must be semver, got %q", errInvalidReleaseEntry, r.MinAppVersion)
	}
	for _, dep := range r.Dependencies {
		if !isValidPluginName(dep.Name) {
			return fmt.Errorf("%w: invalid dependency name %q", errInvalidReleaseEntry, dep.Name)
		}
		if !isValidSemver(dep.MinVersion) {
			return fmt.Errorf("%w: dependency %s min_version must be semver, got %q", errInvalidReleaseEntry, dep.Name, dep.MinVersion)
		}
	}
	if canonical, err := canonicalRepositoryURL(r.RepositoryURL); err != nil || canonical != r.RepositoryURL {
		return fmt.Errorf("%w: repository_url must be a canonical GitHub or GitLab https URL, got %q", errInvalidReleaseEntry, r.RepositoryURL)
	}
	return validateReleaseManifestPath(r.ManifestPath)
}

// VerifyReleaseArtifact verifies fetched artifact bytes against a release's pinned
// artifact_sha256. It hashes archive itself; it never trusts a caller-supplied
// digest. If artifact.ManifestSHA256 is set, manifest bytes are hashed and checked the same way.
//
// Return contract:
//   - error: input cannot be verified (invalid release/pin, wrong release, empty bytes).
//   - Verified=false, Status "verified_mismatch": bytes or commit differ from the pin.
//   - Verified=true, Status "verified": only result that may be trusted.
//
// Callers must gate on Verified. This validates bytes only; it does not fetch them.
func VerifyReleaseArtifact(release RegistryRelease, artifact ReleaseArtifact, archive, manifest []byte) (ReleaseArtifactVerification, error) {
	if err := release.Validate(); err != nil {
		return ReleaseArtifactVerification{}, err
	}
	if artifact.ReleaseID != release.ID {
		return ReleaseArtifactVerification{}, fmt.Errorf("%w: artifact %s does not belong to release %s", errUnverifiedArtifact, artifact.ID, release.ID)
	}
	if len(archive) == 0 {
		return ReleaseArtifactVerification{}, errInvalidArtifactContent
	}
	if artifact.ManifestSHA256 != "" && !isValidArtifactSHA256(artifact.ManifestSHA256) {
		return ReleaseArtifactVerification{}, errInvalidArtifactSHA256
	}

	v := ReleaseArtifactVerification{
		ArtifactID:   artifact.ID,
		ReleaseID:    release.ID,
		SHA256:       digestForBytes(archive),
		PinnedDigest: release.ArtifactSHA256,
		Status:       "verified_mismatch",
	}
	switch {
	case artifact.Name != release.Name || artifact.Version != release.Version:
		v.ErrorMessage = fmt.Sprintf("artifact %q@%q does not match pinned %q@%q", artifact.Name, artifact.Version, release.Name, release.Version)
		return v, nil
	case artifact.CommitSHA != release.CommitSHA:
		v.ErrorMessage = fmt.Sprintf("commit %q does not match pinned %q", artifact.CommitSHA, release.CommitSHA)
		return v, nil
	case artifact.ArtifactURL != release.ArtifactURL:
		v.ErrorMessage = fmt.Sprintf("artifact_url %q does not match pinned %q", artifact.ArtifactURL, release.ArtifactURL)
		return v, nil
	case v.SHA256 != release.ArtifactSHA256:
		v.ErrorMessage = fmt.Sprintf("artifact sha256 %s does not match pinned %s", v.SHA256, release.ArtifactSHA256)
		return v, nil
	case artifact.ManifestSHA256 != "" && len(manifest) == 0:
		v.ErrorMessage = "manifest bytes required for pinned manifest sha256"
		return v, nil
	case artifact.ManifestSHA256 != "" && digestForBytes(manifest) != artifact.ManifestSHA256:
		v.ErrorMessage = fmt.Sprintf("manifest sha256 %s does not match pinned %s", digestForBytes(manifest), artifact.ManifestSHA256)
		return v, nil
	}
	now := time.Now()
	v.Verified = true
	v.Status = "verified"
	v.VerifiedAt = &now
	return v, nil
}

// digestForBytes computes the SHA-256 hex digest of arbitrary bytes.
func digestForBytes(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

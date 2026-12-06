package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	testCommit   = "0123456789012345678901234567890123456789"
	testManifest = "manifest.yaml"
	testArtifact = "https://github.com/owner/expense-tracker/releases/download/v1.2.3/expense-tracker.tar.gz"
	testRepo     = "https://github.com/owner/expense-tracker"
)

// releaseYAML builds a single-release manifest; extra lines are appended under the entry.
func releaseYAML(extra string) string {
	return `releases:
  - name: expense-tracker
    version: 1.2.3
    commit_sha: ` + testCommit + `
    artifact_sha256: ` + sha256Hex([]byte("archive")) + `
    artifact_url: ` + testArtifact + `
    repository_url: ` + testRepo + `
    manifest_path: manifest.yaml
` + extra
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestParseReleaseManifest(t *testing.T) {
	valid := releaseYAML("    is_latest: true\n")
	manifest, err := parseReleaseManifest([]byte(valid))
	if err != nil {
		t.Fatalf("parse valid manifest: %v", err)
	}
	if len(manifest.Releases) != 1 || manifest.Releases[0].Name != "expense-tracker" {
		t.Fatalf("unexpected releases: %+v", manifest.Releases)
	}

	if _, err := parseReleaseManifest([]byte(releaseYAML("    commit_digest: " + testCommit + "\n"))); err != nil {
		t.Fatalf("equal legacy commit_digest must parse: %v", err)
	}
	if _, err := parseReleaseManifest([]byte(strings.ReplaceAll(valid, testCommit, strings.Repeat("a", 64)))); err != nil {
		t.Fatalf("valid 64-char commit must parse: %v", err)
	}

	cases := map[string]string{
		"zero commit 40":         strings.ReplaceAll(valid, testCommit, strings.Repeat("0", 40)),
		"zero commit 64":         strings.ReplaceAll(valid, testCommit, strings.Repeat("0", 64)),
		"invalid semver":         strings.ReplaceAll(valid, "1.2.3", "not-semver"),
		"unknown field":          releaseYAML("    is_latest: true\n    bogus: 1\n"),
		"unknown top-level":      valid + "extra: true\n",
		"second document":        valid + "---\nreleases:\n  - name: other\n",
		"short commit":           strings.ReplaceAll(valid, testCommit, "abc123"),
		"uppercase commit":       strings.ReplaceAll(valid, testCommit, strings.Repeat("A", 40)),
		"non-hex commit":         strings.ReplaceAll(valid, testCommit, strings.Repeat("g", 40)),
		"missing commit":         strings.ReplaceAll(valid, "    commit_sha: "+testCommit+"\n", ""),
		"commit digest mismatch": releaseYAML("    commit_digest: " + strings.Repeat("c", 40) + "\n"),
		"missing artifact hash":  strings.ReplaceAll(valid, "    artifact_sha256: "+sha256Hex([]byte("archive"))+"\n", ""),
		"short artifact hash":    strings.ReplaceAll(valid, sha256Hex([]byte("archive")), "abcd"),
		"upper artifact hash":    strings.ReplaceAll(valid, sha256Hex([]byte("archive")), strings.ToUpper(sha256Hex([]byte("archive")))),
		"http artifact url":      strings.ReplaceAll(valid, "https://", "http://"),
		"artifact userinfo":      strings.ReplaceAll(valid, "https://", "https://user:pw@"),
		"relative artifact url":  strings.ReplaceAll(valid, testArtifact, "/expense-tracker.tar.gz"),
		"missing artifact url":   strings.ReplaceAll(valid, "    artifact_url: "+testArtifact+"\n", ""),
		"missing repository url": strings.ReplaceAll(valid, "    repository_url: "+testRepo+"\n", ""),
		"non-canonical repo url": strings.ReplaceAll(valid, testRepo, testRepo+".git"),
		"untrusted repo host":    strings.ReplaceAll(valid, testRepo, "https://example.com/owner/expense-tracker"),
		"manifest absolute":      strings.ReplaceAll(valid, "manifest_path: manifest.yaml", "manifest_path: /etc/manifest.yaml"),
		"manifest traversal":     strings.ReplaceAll(valid, "manifest_path: manifest.yaml", "manifest_path: ../manifest.yaml"),
		"manifest unnormalized":  strings.ReplaceAll(valid, "manifest_path: manifest.yaml", "manifest_path: ./sub//manifest.yaml"),
		"manifest empty":         strings.ReplaceAll(valid, "manifest_path: manifest.yaml", "manifest_path: \"\""),
		"manifest backslash":     strings.ReplaceAll(valid, "manifest_path: manifest.yaml", "manifest_path: sub\\manifest.yaml"),
		"two latest same plugin": valid + "  - name: expense-tracker\n    version: 1.2.4\n    commit_sha: " + testCommit + "\n    artifact_sha256: " + sha256Hex([]byte("b")) + "\n    artifact_url: " + testArtifact + "\n    manifest_path: manifest.yaml\n    is_latest: true\n",
		"duplicate":              valid + "  - name: expense-tracker\n    version: 1.2.3\n    commit_sha: " + testCommit + "\n    artifact_sha256: " + sha256Hex([]byte("archive")) + "\n    artifact_url: " + testArtifact + "\n    manifest_path: manifest.yaml\n",
	}
	for name, input := range cases {
		if _, err := parseReleaseManifest([]byte(input)); err == nil {
			t.Errorf("%s: expected parse failure", name)
		}
	}
}

func TestVerifyReleaseArtifactHashesBytes(t *testing.T) {
	archive := []byte("archive")
	manifestBytes := []byte("name: expense-tracker\n")
	releaseID := uuid.New()
	release := RegistryRelease{
		ID: releaseID, Name: "expense-tracker", Version: "1.2.3",
		CommitSHA: testCommit, ArtifactSHA256: sha256Hex(archive),
		ArtifactURL: testArtifact, RepositoryURL: testRepo, ManifestPath: testManifest,
	}
	artifact := ReleaseArtifact{
		ID: uuid.New(), ReleaseID: releaseID, Name: "expense-tracker", Version: "1.2.3",
		CommitSHA: testCommit, ArtifactURL: testArtifact, ManifestSHA256: sha256Hex(manifestBytes),
	}

	v, err := VerifyReleaseArtifact(release, artifact, archive, manifestBytes)
	if err != nil {
		t.Fatalf("verify matching bytes: %v", err)
	}
	if !v.Verified || v.Status != "verified" || v.SHA256 != release.ArtifactSHA256 || v.VerifiedAt == nil {
		t.Fatalf("unexpected verification: %+v", v)
	}

	v, err = VerifyReleaseArtifact(release, artifact, []byte("tampered"), manifestBytes)
	if err != nil {
		t.Fatalf("tampered bytes should report mismatch, not error: %v", err)
	}
	if v.Verified || v.Status != "verified_mismatch" || v.SHA256 == release.ArtifactSHA256 {
		t.Fatalf("expected mismatch from computed digest, got %+v", v)
	}

	if v, err = VerifyReleaseArtifact(release, artifact, archive, []byte("other")); err != nil || v.Verified {
		t.Fatalf("manifest mismatch should not verify: %+v err=%v", v, err)
	}
	if v, err = VerifyReleaseArtifact(release, artifact, archive, nil); err != nil || v.Verified {
		t.Fatalf("missing manifest bytes should not verify: %+v err=%v", v, err)
	}

	mismatches := map[string]func(*ReleaseArtifact){
		"name":    func(a *ReleaseArtifact) { a.Name = "other-plugin" },
		"version": func(a *ReleaseArtifact) { a.Version = "9.9.9" },
		"commit":  func(a *ReleaseArtifact) { a.CommitSHA = strings.Repeat("c", 40) },
		"uri":     func(a *ReleaseArtifact) { a.ArtifactURL = "https://evil.example.com/x.tar.gz" },
	}
	for name, mutate := range mismatches {
		other := artifact
		mutate(&other)
		v, err = VerifyReleaseArtifact(release, other, archive, manifestBytes)
		if err != nil || v.Verified || v.Status != "verified_mismatch" || v.ErrorMessage == "" {
			t.Fatalf("%s mismatch must be completed verified_mismatch: %+v err=%v", name, v, err)
		}
	}

	wrong := artifact
	wrong.ReleaseID = uuid.New()
	if _, err = VerifyReleaseArtifact(release, wrong, archive, manifestBytes); err == nil {
		t.Fatal("artifact for other release must error")
	}
	if _, err = VerifyReleaseArtifact(release, artifact, nil, manifestBytes); err == nil {
		t.Fatal("empty archive bytes must error")
	}
	bad := artifact
	bad.ManifestSHA256 = "NOT-HEX"
	if _, err = VerifyReleaseArtifact(release, bad, archive, manifestBytes); err == nil {
		t.Fatal("malformed manifest digest must error")
	}
	invalid := release
	invalid.ArtifactSHA256 = "short"
	if _, err = VerifyReleaseArtifact(invalid, artifact, archive, manifestBytes); err == nil {
		t.Fatal("invalid pinned release must error")
	}
}

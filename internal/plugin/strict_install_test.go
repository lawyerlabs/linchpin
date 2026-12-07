package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const strictInstallRepo = "https://github.com/owner/strict-plugin"

// strictInstallGit fakes git clone. It writes a marker file when invoked, so tests can prove clone was or was not reached.
func strictInstallGit(t *testing.T) (marker string) {
	t.Helper()
	binDir := t.TempDir()
	marker = filepath.Join(t.TempDir(), "cloned")
	script := `#!/bin/sh
if [ "$1" = "clone" ]; then
  echo "$5" >> "` + marker + `"
  mkdir -p "$5"
  printf 'name: strict-plugin\ndisplay_name: Strict\nversion: 1.0.0\ndescription: d\n' > "$5/plugin.yaml"
  echo MIT > "$5/LICENSE"
  exit 0
fi
exit 1
`
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "git"), []byte(script), 0700))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return marker
}

func trustedRelease(repoURL string, trusted, verified bool) RegistryRelease {
	return RegistryRelease{
		ID: uuid.New(), Name: "strict-plugin", Version: "1.0.0", CommitSHA: testCommit,
		ArtifactSHA256: sha256Hex([]byte("a")), ArtifactURL: testArtifact, RepositoryURL: repoURL,
		ManifestPath: testManifest, IsTrusted: trusted, IsVerified: verified,
	}
}

func TestInstallPluginStrictPolicy(t *testing.T) {
	ctx := context.Background()
	cases := map[string]struct {
		releases []RegistryRelease
		wantErr  bool
	}{
		"absent":    {nil, true},
		"untrusted": {[]RegistryRelease{trustedRelease(strictInstallRepo, false, true)}, true},
		// Selection accepts trusted releases before archive bytes establish local verification.
		"unverified":      {[]RegistryRelease{trustedRelease(strictInstallRepo, true, false)}, false},
		"mismatched repo": {[]RegistryRelease{trustedRelease("https://github.com/owner/other", true, true)}, true},
		"ambiguous":       {[]RegistryRelease{trustedRelease(strictInstallRepo, true, true), trustedRelease(strictInstallRepo, true, true)}, true},
		"single trusted":  {[]RegistryRelease{trustedRelease(strictInstallRepo, true, true)}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			marker := strictInstallGit(t)
			repo := NewMockRepository()
			repo.releases[uuid.New()] = tc.releases
			service := NewServiceWithRepository(repo, nil, t.TempDir()).WithStrictInstall()

			installed, err := service.InstallPlugin(ctx, strictInstallRepo)
			_, cloneErr := os.Stat(marker)
			if tc.wantErr {
				require.Error(t, err)
				assert.ErrorIs(t, err, errUntrustedRelease)
				assert.Nil(t, installed)
				assert.Error(t, cloneErr, "strict reject must happen before clone")
				assert.Empty(t, repo.plugins, "strict reject must happen before insert")
				return
			}
			require.NoError(t, err)
			assert.NotNil(t, installed)
			assert.NoError(t, cloneErr)
		})
	}
}

func TestInstallPluginDefaultPolicyLegacyCompatible(t *testing.T) {
	marker := strictInstallGit(t)
	repo := NewMockRepository()
	service := NewServiceWithRepository(repo, nil, t.TempDir())

	installed, err := service.InstallPlugin(context.Background(), strictInstallRepo)
	require.NoError(t, err)
	assert.NotNil(t, installed)
	_, cloneErr := os.Stat(marker)
	assert.NoError(t, cloneErr)
}

// Repo lookup failure must surface as infra error, not be disguised as policy rejection.
type failingTrustedRepo struct{ *MockRepository }

func (f failingTrustedRepo) ListTrustedReleasesByRepositoryURL(context.Context, string) ([]RegistryRelease, error) {
	return nil, errors.New("db down")
}

func TestInstallPluginStrictRepoErrorIsNotPolicy(t *testing.T) {
	marker := strictInstallGit(t)
	service := NewServiceWithRepository(failingTrustedRepo{NewMockRepository()}, nil, t.TempDir()).WithStrictInstall()

	_, err := service.InstallPlugin(context.Background(), strictInstallRepo)
	require.Error(t, err)
	assert.NotErrorIs(t, err, errUntrustedRelease)
	assert.ErrorContains(t, err, "db down")
	_, cloneErr := os.Stat(marker)
	assert.Error(t, cloneErr, "repo error must not reach clone")
}

func TestInstallPluginStrictHostAndDependencyGates(t *testing.T) {
	ctx := context.Background()
	dep := func(name, minVer string) []ReleaseDependency {
		return []ReleaseDependency{{Name: name, MinVersion: minVer}}
	}
	withDeps := func(r RegistryRelease, minApp string, deps []ReleaseDependency) RegistryRelease {
		r.MinAppVersion, r.Dependencies = minApp, deps
		return r
	}
	installedDep := func(name, version string) *Plugin {
		return &Plugin{ID: uuid.New(), Name: name, Version: version}
	}
	cases := map[string]struct {
		hostVersion string
		release     RegistryRelease
		plugins     []*Plugin
		wantErr     error
	}{
		"host meets min":               {"1.4.0", withDeps(trustedRelease(strictInstallRepo, true, true), "1.2.0", nil), nil, nil},
		"host below min":               {"1.1.9", withDeps(trustedRelease(strictInstallRepo, true, true), "1.2.0", nil), nil, errReleaseHostUnsatisfied},
		"host unknown with min":        {"", withDeps(trustedRelease(strictInstallRepo, true, true), "1.2.0", nil), nil, errReleaseHostUnsatisfied},
		"rc host below stable min":     {"0.2.0-rc.1", withDeps(trustedRelease(strictInstallRepo, true, true), "0.2.0", nil), nil, errReleaseHostUnsatisfied},
		"stable host meets stable min": {"0.2.0", withDeps(trustedRelease(strictInstallRepo, true, true), "0.2.0", nil), nil, nil},
		"dependency missing":           {"2.0.0", withDeps(trustedRelease(strictInstallRepo, true, true), "", dep("base-plugin", "1.0.0")), nil, errReleaseHostUnsatisfied},
		"dependency too old":           {"2.0.0", withDeps(trustedRelease(strictInstallRepo, true, true), "", dep("base-plugin", "1.5.0")), []*Plugin{installedDep("base-plugin", "1.0.0")}, errReleaseHostUnsatisfied},
		"dependency satisfied":         {"2.0.0", withDeps(trustedRelease(strictInstallRepo, true, true), "", dep("base-plugin", "1.5.0")), []*Plugin{installedDep("base-plugin", "1.5.0")}, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			marker := strictInstallGit(t)
			repo := NewMockRepository()
			repo.releases[uuid.New()] = []RegistryRelease{tc.release}
			for _, p := range tc.plugins {
				repo.plugins[p.ID] = p
			}
			service := NewServiceWithRepository(repo, nil, t.TempDir()).WithStrictInstall()
			if tc.hostVersion != "" {
				var err error
				service, err = service.WithHostVersion(tc.hostVersion)
				require.NoError(t, err)
			}

			installed, err := service.InstallPlugin(ctx, strictInstallRepo)
			_, cloneErr := os.Stat(marker)
			if tc.wantErr == nil {
				require.NoError(t, err)
				assert.NotNil(t, installed)
				assert.NoError(t, cloneErr)
				return
			}
			assert.ErrorIs(t, err, tc.wantErr)
			assert.Nil(t, installed)
			assert.Error(t, cloneErr, "host/dependency reject must happen before clone")
		})
	}
}

func TestWithHostVersionRejectsNonSemver(t *testing.T) {
	_, err := NewServiceWithRepository(NewMockRepository(), nil, t.TempDir()).WithHostVersion("v1")
	assert.Error(t, err)
}

func TestCompareSemver(t *testing.T) {
	assert.Equal(t, -1, compareSemver("1.2.0", "1.10.0"))
	assert.Equal(t, 1, compareSemver("2.0.0", "1.99.99"))
	assert.Equal(t, -1, compareSemver("1.2.3-rc.1", "1.2.3"))
	assert.Equal(t, -1, compareSemver("1.2.0-beta", "1.2.0"))
	assert.Equal(t, 1, compareSemver("1.2.0-beta.2", "1.2.0-beta.1"))
	assert.Equal(t, -1, compareSemver("1.0.0-alpha", "1.0.0-alpha.1"))
	assert.Equal(t, -1, compareSemver("1.0.0-alpha.1", "1.0.0-alpha.beta"))
	assert.Equal(t, -1, compareSemver("1.0.0-2", "1.0.0-alpha"))
	assert.Equal(t, 0, compareSemver("1.2.3+build.9", "1.2.3+build.1"))
}

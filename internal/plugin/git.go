package plugin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gopkg.in/yaml.v3"
)

// registryReleasesFile is the optional V2 release manifest at the registry root.
const registryReleasesFile = "registry-releases.yaml"

// Repository URL patterns
var (
	githubHTTPSRegex = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+?)(?:\.git)?/?$`)
	gitlabHTTPSRegex = regexp.MustCompile(`^https://gitlab\.com/([^/]+)/([^/]+?)(?:\.git)?/?$`)

	pluginAbs       = filepath.Abs
	pluginEnviron   = os.Environ
	pluginMkdirAll  = os.MkdirAll
	pluginRemoveAll = os.RemoveAll
	pluginStat      = os.Stat
	pluginWriteFile = os.WriteFile

	newRegistryIndexRequest = http.NewRequestWithContext
	fetchRegistryIndexDo    = http.DefaultClient.Do
)

const (
	// DemoInstallFixtureRepositoryURL is an exact demo-mode fixture URL used by
	// local and CI E2E tests to exercise plugin installation without network IO.
	DemoInstallFixtureRepositoryURL = "https://github.com/lawyerlabs/linchpin-demo-admin-plugin"
)

const demoInstallFixtureManifest = `name: demo-admin-install
display_name: Demo Admin Install
version: 1.0.0
description: Demo plugin installed from URL during admin workflow verification
author: HMB Research
license: MIT
homepage: https://github.com/lawyerlabs/linchpin
permissions:
  - storage:read
`

// parseRepositoryType determines the repository type from the URL
func parseRepositoryType(repoURL string) (RepositoryType, error) {
	if githubHTTPSRegex.MatchString(repoURL) {
		return RepoGitHub, nil
	}
	if gitlabHTTPSRegex.MatchString(repoURL) {
		return RepoGitLab, nil
	}
	return "", fmt.Errorf("invalid repository URL: only GitHub and GitLab HTTPS URLs are supported")
}

// isValidRegistryURL validates if a URL is a valid registry URL (GitHub/GitLab repo)
func isValidRegistryURL(repoURL string) bool {
	_, err := parseRepositoryType(repoURL)
	return err == nil
}

// extractRepoInfo extracts owner and repo name from a repository URL
func extractRepoInfo(repoURL string) (owner, repo string, err error) {
	if matches := githubHTTPSRegex.FindStringSubmatch(repoURL); matches != nil {
		return matches[1], strings.TrimSuffix(matches[2], ".git"), nil
	}
	if matches := gitlabHTTPSRegex.FindStringSubmatch(repoURL); matches != nil {
		return matches[1], strings.TrimSuffix(matches[2], ".git"), nil
	}
	return "", "", fmt.Errorf("could not extract repository info from URL")
}

// canonicalRepositoryURL returns the https form of a supported repository URL
// without a .git suffix or trailing slash. Release identity matches on this form.
func canonicalRepositoryURL(repoURL string) (string, error) {
	repoType, err := parseRepositoryType(repoURL)
	if err != nil {
		return "", err
	}
	owner, repo, err := extractRepoInfo(repoURL)
	if err != nil {
		return "", err
	}
	host := "github.com"
	if repoType == RepoGitLab {
		host = "gitlab.com"
	}
	return fmt.Sprintf("https://%s/%s/%s", host, owner, repo), nil
}

// cloneRepository clones a plugin repository to the plugins directory
func (s *Service) cloneRepository(ctx context.Context, repoURL string) (string, error) {
	// Extract repo info for directory naming
	owner, repo, err := extractRepoInfo(repoURL)
	if err != nil {
		return "", err
	}

	// Create plugins directory if it doesn't exist
	if err := pluginMkdirAll(s.pluginDir, 0750); err != nil {
		return "", fmt.Errorf("failed to create plugins directory: %w", err)
	}

	// Target directory
	targetDir := filepath.Join(s.pluginDir, fmt.Sprintf("%s-%s", owner, repo))

	// Remove existing directory if it exists
	if _, err := pluginStat(targetDir); err == nil {
		if err := pluginRemoveAll(targetDir); err != nil {
			return "", fmt.Errorf("failed to remove existing plugin directory: %w", err)
		}
	}

	cloneURL := repoURL
	usingDemoFixture := false
	if shouldUseDemoInstallFixture(repoURL) {
		var cleanup func()
		cloneURL, cleanup, err = createDemoInstallFixtureRepository(ctx)
		if err != nil {
			return "", err
		}
		usingDemoFixture = true
		defer cleanup()
	}

	// Clone the repository
	log.Info().Str("url", repoURL).Str("target", targetDir).Msg("Cloning plugin repository")

	cloneArgs := []string{"clone", "--depth", "1", cloneURL, targetDir}
	if usingDemoFixture {
		cloneArgs = append([]string{"-c", "protocol.file.allow=always"}, cloneArgs...)
	}
	cmd := exec.CommandContext(ctx, "git", cloneArgs...)
	cmd.Env = append(pluginEnviron(), "GIT_TERMINAL_PROMPT=0")

	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git clone failed: %s: %w", string(output), err)
	}

	// Verify plugin.yaml exists
	manifestPath := filepath.Join(targetDir, "plugin.yaml")
	if _, err := pluginStat(manifestPath); os.IsNotExist(err) {
		if cleanErr := pluginRemoveAll(targetDir); cleanErr != nil {
			log.Warn().Err(cleanErr).Str("dir", targetDir).Msg("Failed to clean up cloned directory")
		}
		return "", fmt.Errorf("repository does not contain a plugin.yaml file")
	}

	// Verify LICENSE file exists
	if !hasLicenseFile(targetDir) {
		if cleanErr := pluginRemoveAll(targetDir); cleanErr != nil {
			log.Warn().Err(cleanErr).Str("dir", targetDir).Msg("Failed to clean up cloned directory")
		}
		return "", fmt.Errorf("repository does not contain a LICENSE file (open source license required)")
	}

	return targetDir, nil
}

func shouldUseDemoInstallFixture(repoURL string) bool {
	return os.Getenv("DEMO_MODE") == "true" && repoURL == DemoInstallFixtureRepositoryURL
}

func createDemoInstallFixtureRepository(ctx context.Context) (string, func(), error) {
	tempDir, err := os.MkdirTemp("", "linchpin-demo-plugin-*")
	if err != nil {
		return "", nil, fmt.Errorf("create demo plugin fixture: %w", err)
	}

	cleanup := func() {
		if cleanErr := pluginRemoveAll(tempDir); cleanErr != nil {
			log.Warn().Err(cleanErr).Str("dir", tempDir).Msg("Failed to clean up demo plugin fixture")
		}
	}

	repoDir := filepath.Join(tempDir, "repo")
	if err := pluginMkdirAll(repoDir, 0750); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("create demo plugin repository: %w", err)
	}
	if err := pluginWriteFile(filepath.Join(repoDir, "plugin.yaml"), []byte(demoInstallFixtureManifest), 0600); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("write demo plugin manifest: %w", err)
	}
	if err := pluginWriteFile(filepath.Join(repoDir, "LICENSE"), []byte("MIT\n"), 0600); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("write demo plugin license: %w", err)
	}
	if err := runDemoInstallFixtureGit(ctx, repoDir, "init", "--quiet"); err != nil {
		cleanup()
		return "", nil, err
	}
	if err := runDemoInstallFixtureGit(ctx, repoDir, "add", "plugin.yaml", "LICENSE"); err != nil {
		cleanup()
		return "", nil, err
	}
	if err := runDemoInstallFixtureGit(
		ctx,
		repoDir,
		"-c",
		"user.name=Linchpin Demo",
		"-c",
		"user.email=demo@example.com",
		"-c",
		"commit.gpgsign=false",
		"commit",
		"--quiet",
		"-m",
		"Add demo install plugin",
	); err != nil {
		cleanup()
		return "", nil, err
	}

	cloneURL := (&url.URL{Scheme: "file", Path: repoDir}).String()
	return cloneURL, cleanup, nil
}

func runDemoInstallFixtureGit(ctx context.Context, repoDir string, args ...string) error {
	cmdArgs := append([]string{"-C", repoDir}, args...)
	cmd := exec.CommandContext(ctx, "git", cmdArgs...)
	cmd.Env = append(pluginEnviron(), "GIT_TERMINAL_PROMPT=0")

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s failed: %s: %w", strings.Join(args, " "), string(output), err)
	}
	return nil
}

// updateRepository pulls the latest changes for a plugin
// nolint:unused // Reserved for UpdatePlugin implementation
func (s *Service) updateRepository(ctx context.Context, pluginName string) error {
	pluginPath := s.getPluginPath(pluginName)
	if pluginPath == "" {
		return fmt.Errorf("plugin not found in filesystem")
	}

	// Validate pluginPath is within the expected plugins directory
	absPluginPath, err := pluginAbs(pluginPath)
	if err != nil {
		return fmt.Errorf("invalid plugin path: %w", err)
	}
	absPluginDir, err := pluginAbs(s.pluginDir)
	if err != nil {
		return fmt.Errorf("invalid plugin directory: %w", err)
	}
	if !strings.HasPrefix(absPluginPath, absPluginDir+string(filepath.Separator)) {
		return fmt.Errorf("plugin path is outside the plugins directory")
	}

	cmd := exec.CommandContext(ctx, "git", "-C", absPluginPath, "pull", "--ff-only")
	cmd.Env = append(pluginEnviron(), "GIT_TERMINAL_PROMPT=0")

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git pull failed: %s: %w", string(output), err)
	}

	return nil
}

// removePluginFiles removes the plugin files from the filesystem
func (s *Service) removePluginFiles(pluginName string) error {
	// Find the plugin directory
	entries, err := os.ReadDir(s.pluginDir)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		// Check if this directory contains the plugin
		manifestPath := filepath.Join(s.pluginDir, entry.Name(), "plugin.yaml")
		manifest, err := LoadManifest(manifestPath)
		if err != nil {
			continue
		}

		if manifest.Name == pluginName {
			return os.RemoveAll(filepath.Join(s.pluginDir, entry.Name()))
		}
	}

	return fmt.Errorf("plugin directory not found")
}

// getPluginPath returns the filesystem path for a plugin
// nolint:unused // Reserved for UpdatePlugin implementation
func (s *Service) getPluginPath(pluginName string) string {
	entries, err := os.ReadDir(s.pluginDir)
	if err != nil {
		return ""
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		manifestPath := filepath.Join(s.pluginDir, entry.Name(), "plugin.yaml")
		manifest, err := LoadManifest(manifestPath)
		if err != nil {
			continue
		}

		if manifest.Name == pluginName {
			return filepath.Join(s.pluginDir, entry.Name())
		}
	}

	return ""
}

// hasLicenseFile checks if the directory contains a LICENSE file
func hasLicenseFile(dir string) bool {
	licenseFiles := []string{
		"LICENSE",
		"LICENSE.txt",
		"LICENSE.md",
		"LICENSE.MIT",
		"LICENSE.Apache",
		"COPYING",
		"COPYING.txt",
	}

	for _, name := range licenseFiles {
		if _, err := pluginStat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}

	return false
}

// registryRawURL maps a github.com or gitlab.com registry URL to the raw URL of file on main.
func registryRawURL(registryURL, file string) (string, error) {
	u, err := url.Parse(registryURL)
	if err != nil {
		return "", fmt.Errorf("invalid registry URL: %w", err)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch u.Host {
	case "github.com":
		if len(parts) < 2 {
			return "", fmt.Errorf("invalid GitHub URL format")
		}
		return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/main/%s", parts[0], parts[1], file), nil
	case "gitlab.com":
		if len(parts) < 2 {
			return "", fmt.Errorf("invalid GitLab URL format")
		}
		return fmt.Sprintf("https://gitlab.com/%s/%s/-/raw/main/%s", parts[0], parts[1], file), nil
	default:
		return "", fmt.Errorf("unsupported registry host: %s", u.Host)
	}
}

// fetchRegistryFile GETs rawURL. Body is returned only on HTTP 200; other statuses are the caller's call.
func fetchRegistryFile(ctx context.Context, rawURL string) (int, []byte, error) {
	req, err := newRegistryIndexRequest(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to create request: %w", err)
	}
	resp, err := fetchRegistryIndexDo(req)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to fetch registry index: %w", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			log.Warn().Err(err).Msg("Failed to close response body")
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil, nil
	}
	output, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to read registry index: %w", err)
	}
	return resp.StatusCode, output, nil
}

// FetchRegistryIndex fetches the plugins.yaml index from a registry
func (s *Service) FetchRegistryIndex(ctx context.Context, registryURL string) (*RegistryIndex, error) {
	rawURL, err := registryRawURL(registryURL, "plugins.yaml")
	if err != nil {
		return nil, err
	}
	status, output, err := fetchRegistryFile(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch registry index: HTTP %d", status)
	}

	// Parse the index
	var index RegistryIndex
	if err := parseRegistryIndex(output, &index); err != nil {
		return nil, fmt.Errorf("failed to parse registry index: %w", err)
	}

	return &index, nil
}

// parseRegistryIndex parses the YAML content of a registry index
func parseRegistryIndex(data []byte, index *RegistryIndex) error {
	return parseManifestYAML(data, index)
}

// parseManifestYAML is a helper to parse YAML content
func parseManifestYAML(data []byte, v interface{}) error {
	return yaml.Unmarshal(data, v)
}

// SyncRegistry fetches and caches the plugin list from a registry
func (s *Service) SyncRegistry(ctx context.Context, registryID uuid.UUID) error {
	registry, err := s.GetRegistry(ctx, registryID)
	if err != nil {
		return err
	}

	index, err := s.FetchRegistryIndex(ctx, registry.URL)
	if err != nil {
		return fmt.Errorf("failed to sync registry %s: %w", registry.Name, err)
	}

	releases, err := s.fetchRegistryReleases(ctx, registry.URL)
	if err != nil {
		return fmt.Errorf("failed to sync registry %s: %w", registry.Name, err)
	}
	if releases != nil {
		// V2 registry: releases and last-synced persist together or not at all.
		if err := s.repo.ReplaceRegistryReleases(ctx, registryID, releases, time.Now()); err != nil {
			return fmt.Errorf("failed to sync registry %s: %w", registry.Name, err)
		}
	} else if err := s.UpdateRegistryLastSynced(ctx, registryID); err != nil {
		// Legacy registry: last-synced is best-effort, as before.
		log.Warn().Err(err).Str("registry", registry.Name).Msg("Failed to update last synced")
	}

	log.Info().
		Str("registry", registry.Name).
		Int("plugins", len(index.Plugins)).
		Int("releases", len(releases)).
		Msg("Synced registry")

	return nil
}

// fetchRegistryReleases fetches and strictly validates registry-releases.yaml.
// Returns (nil, nil) when the registry has no V2 release manifest (HTTP 404).
func (s *Service) fetchRegistryReleases(ctx context.Context, registryURL string) ([]RegistryRelease, error) {
	rawURL, err := registryRawURL(registryURL, registryReleasesFile)
	if err != nil {
		return nil, err
	}
	status, output, err := fetchRegistryFile(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, nil
	default:
		return nil, fmt.Errorf("failed to fetch %s: HTTP %d", registryReleasesFile, status)
	}
	manifest, err := parseReleaseManifest(output)
	if err != nil {
		return nil, err
	}
	return manifest.Releases, nil
}

// SearchPlugins searches for plugins across all active registries
func (s *Service) SearchPlugins(ctx context.Context, query string) ([]PluginSearchResult, error) {
	registries, err := s.ListRegistries(ctx)
	if err != nil {
		return nil, err
	}

	var results []PluginSearchResult
	query = strings.ToLower(query)

	for _, registry := range registries {
		if !registry.IsActive {
			continue
		}

		index, err := s.FetchRegistryIndex(ctx, registry.URL)
		if err != nil {
			log.Warn().Err(err).Str("registry", registry.Name).Msg("Failed to fetch registry")
			continue
		}

		for _, plugin := range index.Plugins {
			// Search in name, display name, description, and tags
			if matchesSearch(plugin, query) {
				results = append(results, PluginSearchResult{
					Plugin:   plugin,
					Registry: registry.Name,
				})
			}
		}
	}

	return results, nil
}

// matchesSearch checks if a plugin matches the search query
func matchesSearch(plugin PluginInfo, query string) bool {
	if strings.Contains(strings.ToLower(plugin.Name), query) {
		return true
	}
	if strings.Contains(strings.ToLower(plugin.DisplayName), query) {
		return true
	}
	if strings.Contains(strings.ToLower(plugin.Description), query) {
		return true
	}
	for _, tag := range plugin.Tags {
		if strings.Contains(strings.ToLower(tag), query) {
			return true
		}
	}
	return false
}

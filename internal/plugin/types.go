package plugin

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// PluginState represents the lifecycle state of a plugin
type PluginState string

const (
	StateInstalled PluginState = "installed"
	StateEnabled   PluginState = "enabled"
	StateDisabled  PluginState = "disabled"
	StateFailed    PluginState = "failed"
)

// RepositoryType represents the source control type
type RepositoryType string

const (
	RepoGitHub RepositoryType = "github"
	RepoGitLab RepositoryType = "gitlab"
)

// Registry represents a plugin marketplace source
type Registry struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	URL          string     `json:"url"`
	Description  string     `json:"description,omitempty"`
	IsOfficial   bool       `json:"is_official"`
	IsActive     bool       `json:"is_active"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// Plugin represents an installed plugin
type Plugin struct {
	ID                 uuid.UUID       `json:"id"`
	Name               string          `json:"name"`
	DisplayName        string          `json:"display_name"`
	Description        string          `json:"description,omitempty"`
	Version            string          `json:"version"`
	RepositoryURL      string          `json:"repository_url"`
	RepositoryType     RepositoryType  `json:"repository_type"`
	Author             string          `json:"author,omitempty"`
	License            string          `json:"license,omitempty"`
	HomepageURL        string          `json:"homepage_url,omitempty"`
	State              PluginState     `json:"state"`
	GrantedPermissions []string        `json:"granted_permissions"`
	Manifest           json.RawMessage `json:"manifest"`
	InstalledAt        time.Time       `json:"installed_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

// TenantPlugin represents a plugin enabled for a specific tenant
type TenantPlugin struct {
	ID        uuid.UUID       `json:"id"`
	TenantID  uuid.UUID       `json:"tenant_id"`
	PluginID  uuid.UUID       `json:"plugin_id"`
	IsEnabled bool            `json:"is_enabled"`
	Settings  json.RawMessage `json:"settings,omitempty"`
	EnabledAt *time.Time      `json:"enabled_at,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`

	// Joined fields
	Plugin *Plugin `json:"plugin,omitempty"`
}

// PluginMigration tracks applied migrations for a plugin
type PluginMigration struct {
	ID        uuid.UUID `json:"id"`
	PluginID  uuid.UUID `json:"plugin_id"`
	Version   string    `json:"version"`
	Filename  string    `json:"filename"`
	AppliedAt time.Time `json:"applied_at"`
	Checksum  string    `json:"checksum,omitempty"`
}

// PluginInfo represents plugin information from a registry
type PluginInfo struct {
	Name        string   `yaml:"name" json:"name"`
	DisplayName string   `yaml:"display_name" json:"display_name"`
	Description string   `yaml:"description,omitempty" json:"description,omitempty"`
	Repository  string   `yaml:"repository" json:"repository"`
	Version     string   `yaml:"version" json:"version"`
	Author      string   `yaml:"author,omitempty" json:"author,omitempty"`
	License     string   `yaml:"license,omitempty" json:"license,omitempty"`
	Tags        []string `yaml:"tags,omitempty" json:"tags,omitempty"`
	Downloads   int      `yaml:"downloads,omitempty" json:"downloads,omitempty"`
	Stars       int      `yaml:"stars,omitempty" json:"stars,omitempty"`
}

// RegistryIndex represents the structure of a registry's plugins.yaml
type RegistryIndex struct {
	Version int          `yaml:"version" json:"version"`
	Plugins []PluginInfo `yaml:"plugins" json:"plugins"`
}

// CreateRegistryRequest represents a request to add a new registry
type CreateRegistryRequest struct {
	Name        string `json:"name" validate:"required,min=1,max=255"`
	URL         string `json:"url" validate:"required,url"`
	Description string `json:"description,omitempty"`
}

// RegistryRelease represents a trusted immutable release pinned to a registry
// source. A release pins a plugin to a full commit id and to the SHA-256 of its
// artifact bytes. IsLatest is the single authoritative "latest" state.
type RegistryRelease struct {
	ID             uuid.UUID           `json:"id" yaml:"-"`
	RegistryID     uuid.UUID           `json:"registry_id" yaml:"-"`
	Name           string              `json:"name" yaml:"name"`
	Version        string              `json:"version" yaml:"version"`
	CommitSHA      string              `json:"commit_sha" yaml:"commit_sha"`
	CommitDigest   string              `json:"commit_digest,omitempty" yaml:"commit_digest,omitempty"`
	ArtifactSHA256 string              `json:"artifact_sha256" yaml:"artifact_sha256"`
	ArtifactURL    string              `json:"artifact_url" yaml:"artifact_url"`
	RepositoryURL  string              `json:"repository_url" yaml:"repository_url"`
	ManifestPath   string              `json:"manifest_path" yaml:"manifest_path"`
	Description    string              `json:"description,omitempty" yaml:"description,omitempty"`
	MinAppVersion  string              `json:"min_app_version,omitempty" yaml:"min_app_version,omitempty"`
	Dependencies   []ReleaseDependency `json:"dependencies,omitempty" yaml:"dependencies,omitempty"`
	IsLatest       bool                `json:"is_latest" yaml:"is_latest"`
	IsTrusted      bool                `json:"is_trusted" yaml:"is_trusted"`
	// IsVerified is set only by local artifact verification, never from the registry manifest.
	IsVerified  bool      `json:"is_verified" yaml:"-"`
	PublishedAt time.Time `json:"published_at" yaml:"-"`
	UpdatedAt   time.Time `json:"updated_at" yaml:"-"`
}

// ReleaseDependency is a plugin that must be installed at min_version or newer.
type ReleaseDependency struct {
	Name       string `json:"name" yaml:"name"`
	MinVersion string `json:"min_version" yaml:"min_version"`
}

// ReleaseArtifact is registry-side metadata for a release artifact. It carries no
// digest of its own: the verifier hashes the fetched bytes and compares them to
// RegistryRelease.ArtifactSHA256.
type ReleaseArtifact struct {
	ID             uuid.UUID `json:"id"`
	ReleaseID      uuid.UUID `json:"release_id"`
	Name           string    `json:"name"`
	Version        string    `json:"version"`
	CommitSHA      string    `json:"commit_sha"`
	ArtifactURL    string    `json:"artifact_url"`
	FileNames      []string  `json:"file_names"`
	ManifestSHA256 string    `json:"manifest_sha256,omitempty"`
}

// ReleaseArtifactVerification represents the verification state of a release artifact.
// Verification confirms the artifact's digest matches the pinned commit digest.
type ReleaseArtifactVerification struct {
	ArtifactID   uuid.UUID  `json:"artifact_id"`
	ReleaseID    uuid.UUID  `json:"release_id"`
	Verified     bool       `json:"verified"`
	SHA256       string     `json:"sha256"`
	PinnedDigest string     `json:"pinned_digest"`
	Status       string     `json:"status"` // verified, verified_mismatch, not_pinned
	ErrorMessage string     `json:"error_message,omitempty"`
	VerifiedAt   *time.Time `json:"verified_at,omitempty"`
	Verifier     string     `json:"verifier,omitempty"`
}

// RegistryReleaseIndex represents the structure of a registry's trusted releases.yaml
type RegistryReleaseIndex struct {
	Version  int               `yaml:"version" json:"version"`
	Releases []RegistryRelease `yaml:"releases" json:"releases"`
}

// ReleaseManifest represents the trusted immutable release manifest declared by a registry.
// It declares the trusted release entries and pins them to immutable commit digests
// with SHA-256 verification of the release artifact.
type ReleaseManifest struct {
	Releases []RegistryRelease `yaml:"releases" json:"releases"`
}

// InstallPluginRequest represents a request to install a plugin
type InstallPluginRequest struct {
	RepositoryURL string `json:"repository_url" validate:"required,url"`
}

// EnablePluginRequest represents a request to enable a plugin with permissions
type EnablePluginRequest struct {
	GrantedPermissions []string `json:"granted_permissions"`
}

// TenantPluginSettingsRequest represents a request to update tenant plugin settings
type TenantPluginSettingsRequest struct {
	Settings json.RawMessage `json:"settings"`
}

// PluginSearchResult represents search results from registries
type PluginSearchResult struct {
	Plugin   PluginInfo `json:"plugin"`
	Registry string     `json:"registry"`
}

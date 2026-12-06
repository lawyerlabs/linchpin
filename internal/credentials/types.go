package credentials

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Errors returned by the service. Handlers map them to HTTP statuses.
var (
	ErrUnknownProvider       = errors.New("unknown provider")
	ErrProviderNotConfigured = errors.New("provider not configured for this workspace")
	ErrNotFound              = errors.New("credential not found")
	ErrNotAcknowledged       = errors.New("an admin has not acknowledged sending workspace data to this provider")
	ErrProviderAssigned      = errors.New("provider is assigned to one or more agents")
)

// Call identifies an outbound call that needs a provider's credentials.
type Call struct {
	TenantID string
	UserID   string
	Provider string
	Feature  string
}

// Outcomes recorded in the provider call audit.
const (
	OutcomeReleased = "released"
	OutcomeRefused  = "refused"
)

// ValidationError is a problem with the values an admin submitted.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// MaxValueLength bounds one stored value.
const MaxValueLength = 4096

// Field is one value a provider needs. Secret fields are never returned; others are shown in full.
type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"`
	Optional bool   `json:"optional,omitempty"`
}

// Provider is an outside service a tenant can hold credentials for.
type Provider struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Description string  `json:"description,omitempty"`
	Fields      []Field `json:"fields"`
}

// ProviderSource lists the providers available to a tenant.
type ProviderSource func(ctx context.Context, tenantID string) ([]Provider, error)

// ProviderAI is the core AI assistant provider. Further AI entries are ProviderAIPrefix + slug.
const (
	ProviderAI       = "ai"
	ProviderAIPrefix = "ai."
)

var aiSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// IsAIProvider reports whether id is the core AI provider or a valid named AI entry.
func IsAIProvider(id string) bool {
	if id == ProviderAI {
		return true
	}
	slug, ok := strings.CutPrefix(id, ProviderAIPrefix)
	return ok && aiSlugPattern.MatchString(slug)
}

// AI provider fields.
const (
	FieldBaseURL = "base_url"
	FieldModel   = "model"
	FieldAPIKey  = "api_key"
	FieldLabel   = "label"
)

// CoreProviders are the providers built into Linchpin. Plugins add their own (ADR-005).
func CoreProviders(context.Context, string) ([]Provider, error) {
	return []Provider{{
		ID:          ProviderAI,
		Label:       "AI assistant",
		Description: "An OpenAI-compatible chat completions endpoint used by the Linchpin assistant.",
		Fields: []Field{
			{Name: FieldBaseURL, Label: "Base URL"},
			{Name: FieldModel, Label: "Model"},
			{Name: FieldAPIKey, Label: "API key", Secret: true},
		},
	}}, nil
}

// aiEntryFields are the fields of a named AI entry. Its model is optional so an admin can
// store the endpoint and key before choosing a default model.
func aiEntryFields() []Field {
	return []Field{
		{Name: FieldLabel, Label: "Label"},
		{Name: FieldBaseURL, Label: "Base URL"},
		{Name: FieldModel, Label: "Default model", Optional: true},
		{Name: FieldAPIKey, Label: "API key", Secret: true},
	}
}

// FieldStatus describes one stored field without revealing a secret.
type FieldStatus struct {
	Field
	Configured bool       `json:"configured"`
	Last4      string     `json:"last4,omitempty"`
	Value      string     `json:"value,omitempty"`
	UpdatedBy  *string    `json:"updated_by,omitempty"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
}

// Acknowledgement records an admin's consent to send workspace data to a provider.
type Acknowledgement struct {
	AcknowledgedBy string    `json:"acknowledged_by"`
	AcknowledgedAt time.Time `json:"acknowledged_at"`
}

// ProviderStatus is what admins see for one provider. Available is false when stored values
// belong to a provider that is no longer offered, such as a removed plugin.
type ProviderStatus struct {
	ID              string           `json:"id"`
	Label           string           `json:"label"`
	Description     string           `json:"description,omitempty"`
	Available       bool             `json:"available"`
	Configured      bool             `json:"configured"`
	Fields          []FieldStatus    `json:"fields"`
	Acknowledgement *Acknowledgement `json:"acknowledgement,omitempty"`
}

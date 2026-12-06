package credentials

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lawyerlabs/linchpin/internal/models"
)

// MaxModelLength bounds a model name.
const MaxModelLength = 200

// Assignments lists a tenant's chat agent model assignments.
func (s *Service) Assignments(ctx context.Context, tenantID string) ([]models.AgentModelAssignment, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.repo.ListAssignments(ctx, tenantID)
}

// Assignment returns the provider and model one agent uses. It returns ErrNotFound when none is set.
func (s *Service) Assignment(ctx context.Context, tenantID, agentID string) (*models.AgentModelAssignment, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.repo.GetAssignment(ctx, tenantID, agentID)
}

// Assign points one agent at a configured AI provider entry and model. The caller checks that
// agentID is a known agent.
func (s *Service) Assign(ctx context.Context, tenantID, userID, agentID, providerID, model string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if !IsAIProvider(providerID) {
		return &ValidationError{Message: "choose an AI provider"}
	}
	provider, err := s.provider(ctx, tenantID, providerID)
	if err != nil {
		return err
	}
	if err := s.repo.LockProvider(ctx, tenantID, providerID); err != nil {
		return err
	}
	stored, err := s.repo.ListCredentials(ctx, tenantID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, row := range stored {
		if row.Provider == providerID {
			have[row.Field] = true
		}
	}
	for _, field := range provider.Fields {
		if !field.Optional && !have[field.Name] {
			return &ValidationError{Message: fmt.Sprintf("configure %s before assigning it", provider.Label)}
		}
	}
	model = strings.TrimSpace(model)
	if n := utf8.RuneCountInString(model); n == 0 || n > MaxModelLength {
		return &ValidationError{Message: fmt.Sprintf("model must be 1 to %d characters", MaxModelLength)}
	}
	if strings.IndexFunc(model, unicode.IsControl) >= 0 {
		return &ValidationError{Message: "model contains invalid characters"}
	}
	var by *string
	if userID != "" {
		by = &userID
	}
	return s.repo.UpsertAssignment(ctx, &models.AgentModelAssignment{
		TenantID: tenantID, AgentID: agentID, Provider: providerID, Model: model, UpdatedBy: by, UpdatedAt: s.now().UTC(),
	})
}

// Unassign removes an agent's assignment. It returns ErrNotFound when none is set.
func (s *Service) Unassign(ctx context.Context, tenantID, agentID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	removed, err := s.repo.DeleteAssignment(ctx, tenantID, agentID)
	if err != nil {
		return err
	}
	if removed == 0 {
		return ErrNotFound
	}
	return nil
}

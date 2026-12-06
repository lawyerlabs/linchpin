package contacts

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

type Matter struct {
	ID                  string         `json:"id"`
	TenantID            string         `json:"tenant_id"`
	ContactID           string         `json:"contact_id"`
	Name                string         `json:"name"`
	ResponsibleLawyerID *string        `json:"responsible_lawyer_id,omitempty"`
	Tags                pq.StringArray `json:"tags" gorm:"type:text[];default:'{}'"`
}

type CreateMatterRequest struct {
	Name string   `json:"name"`
	Tags []string `json:"tags,omitempty"`
}

type MatterAccess struct {
	Restricted bool     `json:"restricted"`
	UserIDs    []string `json:"user_ids"`
}

func (s *Service) CanViewMatter(ctx context.Context, tenantID, schema, matterID, userID string) (bool, error) {
	return s.repo.CanViewMatter(ctx, schema, tenantID, matterID, userID)
}

func (s *Service) ListVisibleMatters(ctx context.Context, tenantID, schema, contactID, userID string) ([]Matter, error) {
	return s.repo.ListVisibleMatters(ctx, schema, tenantID, contactID, userID)
}

func (s *Service) GetVisibleMatter(ctx context.Context, tenantID, schema, matterID, userID string) (*Matter, error) {
	return s.repo.GetVisibleMatter(ctx, schema, tenantID, matterID, userID)
}

func (s *Service) GetMatterAccess(ctx context.Context, tenantID, schema, matterID, actorID string) (*MatterAccess, error) {
	return s.repo.GetMatterAccess(ctx, schema, tenantID, matterID, actorID)
}

func (s *Service) SetMatterAccess(ctx context.Context, tenantID, schema, matterID, actorID string, restricted bool, userIDs []string) error {
	return s.repo.SetMatterAccess(ctx, schema, tenantID, matterID, actorID, restricted, userIDs)
}

var ErrInvalidMatterName = errors.New("matter name must contain 1 to 255 characters")
var ErrMatterClient = errors.New("select an active client in this tenant")
var ErrMatterNotFound = errors.New("matter not found")
var ErrMatterAccessForbidden = errors.New("only an active tenant owner or admin can manage matter access")
var ErrMatterAccessMembers = errors.New("access list must contain distinct active tenant members")

func (s *Service) CreateMatter(ctx context.Context, tenantID, schema, contactID, name string) (*Matter, error) {
	return s.createMatter(ctx, tenantID, schema, contactID, name, nil, nil)
}

func (s *Service) CreateMatterForUser(ctx context.Context, tenantID, schema, contactID, actor string, req CreateMatterRequest) (*Matter, error) {
	return s.createMatter(ctx, tenantID, schema, contactID, req.Name, &actor, req.Tags)
}

func (s *Service) createMatter(ctx context.Context, tenantID, schema, contactID, name string, lawyer *string, tags []string) (*Matter, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 255 {
		return nil, ErrInvalidMatterName
	}
	normalized, err := NormalizeTags(tags)
	if err != nil {
		return nil, err
	}
	matter := &Matter{ID: uuid.NewString(), TenantID: tenantID, ContactID: contactID, Name: name, ResponsibleLawyerID: lawyer, Tags: normalized}
	if err := s.repo.CreateMatter(ctx, schema, matter); err != nil {
		return nil, err
	}
	return matter, nil
}

func (s *Service) ListMatters(ctx context.Context, tenantID, schema, contactID string) ([]Matter, error) {
	return s.repo.ListMatters(ctx, schema, tenantID, contactID)
}

func (s *Service) GetMatter(ctx context.Context, tenantID, schema, matterID string) (*Matter, error) {
	return s.repo.GetMatter(ctx, schema, tenantID, matterID)
}

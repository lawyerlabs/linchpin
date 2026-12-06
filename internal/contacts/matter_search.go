package contacts

import (
	"context"
	"strings"

	"github.com/lawyerlabs/linchpin/internal/database"
)

const matterSearchLimit = 10

// MatterSearchResult carries client context so two matters for one client stay distinguishable.
type MatterSearchResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ContactID  string `json:"contact_id"`
	ClientName string `json:"client_name"`
}

func (s *Service) SearchMatters(ctx context.Context, tenantID, schema, userID, query string) ([]MatterSearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []MatterSearchResult{}, nil
	}
	return s.repo.SearchMatters(ctx, schema, tenantID, userID, query)
}

// SearchMatters filters visible matters before matching, ordering and limiting,
// so a hidden matter never contributes a result or count.
func (r *GORMRepository) SearchMatters(ctx context.Context, schema, tenantID, userID, query string) ([]MatterSearchResult, error) {
	visible, err := r.visibleMatters(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	contactsTable, err := database.QualifiedTable(schema, "contacts")
	if err != nil {
		return nil, err
	}
	pattern := database.ContainsPattern(query)
	results := []MatterSearchResult{}
	err = visible.
		Select("matters.id, matters.name, matters.contact_id, client.name AS client_name").
		Joins("JOIN "+contactsTable+" client ON client.tenant_id = matters.tenant_id AND client.id = matters.contact_id").
		Where("matters.name ILIKE ? OR client.name ILIKE ?", pattern, pattern).
		Order("matters.name, client.name, matters.id").
		Limit(matterSearchLimit).
		Scan(&results).Error
	return results, err
}

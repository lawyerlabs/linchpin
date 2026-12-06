package tasks

import (
	"context"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// SampleMatter is what creating the onboarding sample produced.
type SampleMatter struct {
	Matter contacts.Matter `json:"matter"`
	Tasks  []Task          `json:"tasks"`
}

// CreateSample creates the firm's sample client and matter and, when templateID is
// set, applies that task template to it, all in one transaction. Owners and admins only.
func (r *Repository) CreateSample(ctx context.Context, s Scope, templateID string) (SampleMatter, error) {
	var out SampleMatter
	err := r.manage(ctx, s, func(ctx context.Context) error {
		m, err := contacts.NewGORMRepository(database.Session(ctx, r.db)).CreateSample(ctx, s.Schema, s.Tenant, s.Actor)
		if err != nil {
			return err
		}
		out.Matter, out.Tasks = *m, []Task{}
		if templateID == "" {
			return nil
		}
		out.Tasks, err = r.ApplyTemplate(ctx, s, templateID, m.ID)
		return err
	})
	return out, err
}

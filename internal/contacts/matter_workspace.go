package contacts

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type MatterMetadata struct {
	Reference           string  `json:"reference"`
	NextKeyDate         *string `json:"next_key_date"`
	ResponsibleLawyerID *string `json:"responsible_lawyer_id"`
	// PracticeArea is a code from the firm's practice_areas setting; null clears it.
	PracticeArea *string `json:"practice_area"`
}

type SetMatterMetadataRequest struct {
	MatterMetadata
	// Tags replaces the matter's tags; omit it to keep them.
	Tags     *[]string       `json:"tags,omitempty"`
	Expected *MatterMetadata `json:"expected,omitempty"`
}

type MatterWorkspaceRow struct {
	MatterMetadata
	Stage                 *string        `json:"stage"`
	ID                    string         `json:"id"`
	TenantID              string         `json:"tenant_id"`
	ContactID             string         `json:"contact_id"`
	Name                  string         `json:"name"`
	ClientName            string         `json:"client_name"`
	ResponsibleLawyerName *string        `json:"responsible_lawyer_name"`
	OutstandingReviews    int            `json:"outstanding_reviews"`
	Tags                  pq.StringArray `json:"tags" gorm:"type:text[]"`
}

var ErrMatterMetadata = errors.New("select a valid reference, date, eligible responsible lawyer and practice area")
var ErrMatterMetadataChanged = errors.New("matter details changed; review the current values before saving")
var ErrMatterReference = errors.New("matter reference is already in use")

func (s *Service) ListWorkspaceMatters(ctx context.Context, tenantID, schema, actor string) ([]MatterWorkspaceRow, error) {
	return s.repo.ListWorkspaceMatters(ctx, schema, tenantID, actor, "")
}

func (s *Service) GetWorkspaceMatter(ctx context.Context, tenantID, schema, matterID, actor string) (*MatterWorkspaceRow, error) {
	rows, err := s.repo.ListWorkspaceMatters(ctx, schema, tenantID, actor, matterID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrMatterNotFound
	}
	return &rows[0], nil
}

func (s *Service) SetMatterMetadata(ctx context.Context, tenantID, schema, matterID, actor string, metadata MatterMetadata, expected *MatterMetadata, tags *[]string) error {
	metadata.Reference = strings.TrimSpace(metadata.Reference)
	if metadata.Reference == "" || utf8.RuneCountInString(metadata.Reference) > 64 {
		return ErrMatterMetadata
	}
	if metadata.NextKeyDate != nil {
		if _, err := time.Parse(time.DateOnly, *metadata.NextKeyDate); err != nil {
			return ErrMatterMetadata
		}
	}
	if metadata.ResponsibleLawyerID != nil {
		if _, err := uuid.Parse(*metadata.ResponsibleLawyerID); err != nil {
			return ErrMatterMetadata
		}
	}
	if tags != nil {
		// Validate before the transaction; the repository merges with the stored sample tag.
		if _, err := MergeTags(nil, *tags); err != nil {
			return err
		}
	}
	return s.repo.SetMatterMetadata(ctx, schema, tenantID, matterID, actor, metadata, expected, tags)
}

func (r *GORMRepository) ListWorkspaceMatters(ctx context.Context, schema, tenantID, actor, matterID string) ([]MatterWorkspaceRow, error) {
	visible, err := r.visibleMatters(ctx, schema, tenantID, actor)
	if err != nil {
		return nil, err
	}
	ns, err := database.QuoteIdentifier(schema)
	if err != nil {
		return nil, err
	}
	if matterID != "" {
		visible = visible.Where("matters.id=?", matterID)
	}
	fields := fmt.Sprintf(`matters.id, matters.tenant_id, matters.contact_id, matters.name, matters.reference,
        to_char(matters.next_key_date,'YYYY-MM-DD') AS next_key_date, matters.responsible_lawyer_id, matters.practice_area, matters.tags,
        lawyer.name AS responsible_lawyer_name, client.name AS client_name,
        (SELECT string_agg(b.name || ' › ' || c.name, ' · ' ORDER BY b.name,b.id)
           FROM %[1]s.matter_tasks t
           JOIN %[1]s.task_boards b ON (b.tenant_id,b.id)=(t.tenant_id,t.board_id)
           JOIN %[1]s.task_columns c ON (c.tenant_id,c.board_id,c.id)=(t.tenant_id,t.board_id,t.column_id)
          WHERE t.tenant_id=matters.tenant_id AND t.matter_id=matters.id AND t.whole_matter) AS stage,
        (SELECT count(*) FROM %[1]s.pending_task_reviews p
          WHERE p.matter_id=matters.id AND p.tenant_id=matters.tenant_id) AS outstanding_reviews`, ns)
	rows := []MatterWorkspaceRow{}
	err = visible.Select(fields).
		Joins("JOIN " + ns + ".contacts client ON client.id=matters.contact_id AND client.tenant_id=matters.tenant_id").
		Joins("LEFT JOIN public.users lawyer ON lawyer.id=matters.responsible_lawyer_id").
		Order("client.name,matters.name,matters.id").Scan(&rows).Error
	return rows, err
}

func (r *GORMRepository) SetMatterMetadata(ctx context.Context, schema, tenantID, matterID, actor string, m MatterMetadata, expected *MatterMetadata, tags *[]string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := NewGORMRepository(tx)
		// All metadata edits serialize with grant changes and review decisions on this matter.
		matters, err := repo.tenantTable(ctx, schema, "matters")
		if err != nil {
			return err
		}
		if _, err = repo.GetVisibleMatter(ctx, schema, tenantID, matterID, actor); err != nil {
			return err
		}
		var current struct {
			MatterMetadata
			Tags pq.StringArray `gorm:"type:text[]"`
		}
		err = matters.Session(&gorm.Session{}).Select("reference, responsible_lawyer_id, practice_area, to_char(next_key_date,'YYYY-MM-DD') AS next_key_date, tags").Where("tenant_id=? AND id=?", tenantID, matterID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current).Error
		if err != nil {
			return err
		}
		if _, err = repo.GetVisibleMatter(ctx, schema, tenantID, matterID, actor); err != nil {
			return err
		}
		var manager string
		err = tx.Table("public.tenant_users AS member").Select("member.user_id").Joins("JOIN public.users u ON u.id=member.user_id").Where("member.tenant_id=? AND member.user_id=? AND member.is_active AND u.is_active AND member.role IN ('admin','owner')", tenantID, actor).Clauses(clause.Locking{Strength: "SHARE"}).Take(&manager).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrMatterAccessForbidden
		}
		if err != nil {
			return err
		}
		if expected != nil && !reflect.DeepEqual(*expected, current.MatterMetadata) {
			return ErrMatterMetadataChanged
		}
		if m.ResponsibleLawyerID != nil {
			eligible, err := repo.visibleMatters(ctx, schema, tenantID, *m.ResponsibleLawyerID)
			if err != nil {
				return err
			}
			var id string
			err = eligible.Select("matters.id").Where("matters.id=? AND membership.role IN ('owner','admin','accountant')", matterID).Clauses(clause.Locking{Strength: "SHARE"}).Take(&id).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrMatterMetadata
			}
			if err != nil {
				return err
			}
		}
		// Only a new value must be on the firm's current list; an unchanged one may since have been removed from it.
		if m.PracticeArea != nil && (current.PracticeArea == nil || *current.PracticeArea != *m.PracticeArea) {
			var listed string
			err = tx.Table("public.tenants AS t").Select("t.id").Where(`t.id=? AND EXISTS (SELECT FROM jsonb_array_elements(COALESCE(t.settings->'practice_areas','[]'::jsonb)) a WHERE a->>'code'=?)`, tenantID, *m.PracticeArea).Take(&listed).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrMatterMetadata
			}
			if err != nil {
				return err
			}
		}
		update := map[string]any{"reference": m.Reference, "responsible_lawyer_id": m.ResponsibleLawyerID, "next_key_date": m.NextKeyDate, "practice_area": m.PracticeArea}
		if tags != nil {
			if update["tags"], err = MergeTags(current.Tags, *tags); err != nil {
				return err
			}
		}
		err = matters.Where("tenant_id=? AND id=?", tenantID, matterID).Updates(update).Error
		var pgError *pgconn.PgError
		if errors.As(err, &pgError) && pgError.Code == "23505" && pgError.ConstraintName == "matters_reference_unique" {
			return ErrMatterReference
		}
		return err
	})
}

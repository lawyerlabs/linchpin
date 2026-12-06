package documents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrFileForbidden = errors.New("workspace file access denied")
	ErrFileNotFound  = errors.New("file or destination unavailable")
	ErrInvalidFile   = errors.New("invalid file or destination")
)

type FileActor struct {
	Schema, TenantID, UserID string
}
type FileScope struct {
	CanUnshare bool   `json:"can_unshare"`
	Type       string `json:"type"`
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
}

func (s FileScope) valid() bool {
	return canonicalFileID(s.ID) && (s.Type == "matter" || s.Type == "task")
}

func canonicalFileID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.String() == s
}

type WorkspaceFile struct {
	ID          string      `json:"id"`
	FileName    string      `json:"file_name"`
	FileSize    int64       `json:"file_size"`
	ContentType string      `json:"content_type"`
	CreatedAt   time.Time   `json:"created_at"`
	Scopes      []FileScope `json:"scopes" gorm:"-"`
	CanShare    bool        `json:"can_share"`
}

type WorkspaceFiles struct {
	db    *gorm.DB
	store Store
}

func NewWorkspaceFiles(db *gorm.DB, store Store) *WorkspaceFiles {
	return &WorkspaceFiles{db: db, store: store}
}

// Verify the workspace/schema pair and current human membership independently of token claims.
func (f *WorkspaceFiles) role(ctx context.Context, a FileActor) (string, error) {
	q := database.Session(ctx, f.db).Table("public.tenant_users AS m").Select("m.role").
		Joins("JOIN public.tenants w ON w.id=m.tenant_id").
		Joins("JOIN public.users u ON u.id=m.user_id").
		Where("m.tenant_id=? AND m.user_id=? AND w.schema_name=? AND w.is_active AND m.is_active AND u.is_active AND m.role IN ('owner','admin','accountant','viewer')", a.TenantID, a.UserID, a.Schema)
	q = q.Clauses(clause.Locking{Strength: "SHARE"})
	var role string
	err := q.Take(&role).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrFileForbidden
	}
	return role, err
}

func (f *WorkspaceFiles) visibleRows(ctx context.Context, a FileActor, role, id string, scope *FileScope) ([]WorkspaceFile, error) {
	schema, err := database.QuoteIdentifier(a.Schema)
	if err != nil {
		return nil, err
	}
	db := database.Session(ctx, f.db)
	visible, err := contacts.NewGORMRepository(db).VisibleMatterIDs(ctx, a.Schema, a.TenantID, a.UserID)
	if err != nil {
		return nil, err
	}
	// The destination view maps each supported record to its matter.
	destinations := db.Table(schema+".workspace_file_destinations").
		Where("tenant_id=? AND kind IN ('matter','task') AND (matter_id IN (?) OR matter_id IS NULL)", a.TenantID, visible)
	placements := schema + ".workspace_file_placements"
	query := db.Table(schema+".documents AS d").
		Select(`d.id,d.file_name,d.file_size,d.content_type,d.created_at,p.scope_type,v.id AS scope_id,v.name AS scope_name,
            (p.scope_type,p.scope_id) <> (d.entity_type,d.entity_id) AS secondary,
            (? AND original.id IS NOT NULL) AS can_share`, role != "viewer").
		Joins("JOIN "+placements+" AS p ON p.tenant_id=d.tenant_id AND p.document_id=d.id").
		Joins("JOIN (?) AS v ON v.kind=p.scope_type AND v.id=p.scope_id", destinations).
		Joins("LEFT JOIN (?) AS original ON original.kind=d.entity_type AND original.id=d.entity_id", destinations).
		Where("d.tenant_id=? AND d.entity_type IN ('matter','task') AND d.lifecycle_status=?", a.TenantID, LifecycleStatusActive).
		Order("d.created_at DESC,d.id,p.scope_type,v.name,v.id")
	if id != "" {
		query = query.Where("d.id=?", id)
	}
	if scope != nil {
		selected := db.Table(placements+" AS s").Select("s.document_id").
			Joins("JOIN (?) AS permitted ON permitted.id=s.scope_id AND permitted.kind=s.scope_type", destinations).
			Where("s.tenant_id=? AND s.scope_type=? AND s.scope_id=?", a.TenantID, scope.Type, scope.ID)
		query = query.Where("d.id IN (?)", selected)
	}
	var rows []struct {
		WorkspaceFile                 `gorm:"embedded"`
		ScopeType, ScopeID, ScopeName string
		Secondary                     bool
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	files := []WorkspaceFile{}
	for _, row := range rows {
		if len(files) == 0 || files[len(files)-1].ID != row.ID {
			files = append(files, row.WorkspaceFile)
		}
		current := &files[len(files)-1]
		current.Scopes = append(current.Scopes, FileScope{Type: row.ScopeType, ID: row.ScopeID, Name: row.ScopeName, CanUnshare: row.Secondary && row.CanShare})
	}
	return files, nil
}

func (f *WorkspaceFiles) List(ctx context.Context, a FileActor, scope *FileScope) ([]WorkspaceFile, error) {
	if scope != nil && !scope.valid() {
		return nil, ErrInvalidFile
	}
	var files []WorkspaceFile
	err := database.InTransaction(ctx, f.db, func(ctx context.Context) error {
		role, err := f.role(ctx, a)
		if err != nil {
			return err
		}
		files, err = f.visibleRows(ctx, a, role, "", scope)
		return err
	})
	return files, err
}

// Hold placement and matter rows through the write so granting a reference is serialized with changing visibility.
func (f *WorkspaceFiles) lockDestination(ctx context.Context, a FileActor, sc FileScope) error {
	var matter *string
	switch sc.Type {
	case "task":
		db, err := database.TenantTable(database.Session(ctx, f.db), a.Schema, "matter_tasks")
		if err != nil {
			return err
		}
		var placement struct{ MatterID *string }
		err = db.Select("matter_id").Where("tenant_id=? AND id=?", a.TenantID, sc.ID).Clauses(clause.Locking{Strength: "SHARE"}).Take(&placement).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrFileNotFound
		}
		if err != nil {
			return err
		}
		matter = placement.MatterID
	case "matter":
		matter = &sc.ID
	default:
		return ErrInvalidFile
	}
	if matter == nil {
		return nil
	}
	err := contacts.NewGORMRepository(database.Session(ctx, f.db)).LockWritableMatter(ctx, a.Schema, a.TenantID, *matter, a.UserID)
	if errors.Is(err, contacts.ErrMatterNotFound) {
		return ErrFileNotFound
	}
	return err
}

func (f *WorkspaceFiles) Upload(ctx context.Context, a FileActor, dest FileScope, name, contentType string, size int64, body io.Reader) (WorkspaceFile, error) {
	// Store under an opaque key and keep the original display name, including spaces and Unicode.
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	contentType = normalizeContentType(contentType, name)
	invalidName := name == "." || name == ".." || name == "/" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 255 || strings.IndexFunc(name, unicode.IsControl) >= 0
	invalidContentType := len(contentType) > 100 || strings.IndexFunc(contentType, unicode.IsControl) >= 0
	if !dest.valid() || invalidName || invalidContentType || size < 1 || size > MaxDocumentSizeBytes || body == nil {
		return WorkspaceFile{}, ErrInvalidFile
	}
	doc := Document{
		ID: uuid.NewString(), TenantID: a.TenantID, UploadedBy: a.UserID,
		EntityType: dest.Type, EntityID: dest.ID, FileName: name, FileSize: size, ContentType: contentType,
		CreatedAt: time.Now().UTC(), DocumentType: DocumentTypeSupportingDocument,
		ReviewStatus: ReviewStatusPending, LifecycleStatus: LifecycleStatusActive,
	}
	doc.StorageKey = buildStorageKey(a.TenantID, doc.CreatedAt, doc.ID, "file")
	var file WorkspaceFile
	var saved bool
	err := database.InTransaction(ctx, f.db, func(ctx context.Context) error {
		role, err := f.role(ctx, a)
		if err != nil {
			return err
		}
		if role == "viewer" {
			return ErrFileForbidden
		}
		if err = f.lockDestination(ctx, a, dest); err != nil {
			return err
		}
		limited := &io.LimitedReader{R: body, N: size + 1}
		if err = f.store.Save(ctx, doc.StorageKey, limited); err != nil {
			return err
		}
		saved = true
		if limited.N != 1 {
			return ErrInvalidFile
		}
		table, err := database.TenantTable(database.Session(ctx, f.db), a.Schema, "documents")
		if err != nil {
			return err
		}
		if err = table.Create(documentToModel(&doc)).Error; err != nil {
			return err
		}
		file, err = f.one(ctx, a, role, doc.ID)
		return err
	})
	if saved && err != nil {
		if cleanup := f.store.Delete(context.WithoutCancel(ctx), doc.StorageKey); cleanup != nil {
			return WorkspaceFile{}, errors.Join(err, fmt.Errorf("clean up file: %w", cleanup))
		}
	}
	return file, err
}

func (f *WorkspaceFiles) one(ctx context.Context, a FileActor, role, id string) (WorkspaceFile, error) {
	rows, err := f.visibleRows(ctx, a, role, id, nil)
	if err != nil {
		return WorkspaceFile{}, err
	}
	if len(rows) != 1 {
		return WorkspaceFile{}, ErrFileNotFound
	}
	return rows[0], nil
}
func (f *WorkspaceFiles) lockedDocument(ctx context.Context, a FileActor, id string) (Document, error) {
	var d Document
	q, err := database.TenantTable(database.Session(ctx, f.db), a.Schema, "documents")
	if err != nil {
		return d, err
	}
	err = q.Select("id,entity_type,entity_id,storage_key").Where("tenant_id=? AND id=? AND lifecycle_status=? AND entity_type IN ('matter','task')", a.TenantID, id, LifecycleStatusActive).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return d, ErrFileNotFound
	}
	return d, err
}
func (f *WorkspaceFiles) Open(ctx context.Context, a FileActor, id string) (WorkspaceFile, io.ReadCloser, error) {
	if !canonicalFileID(id) {
		return WorkspaceFile{}, nil, ErrInvalidFile
	}
	var file WorkspaceFile
	var reader io.ReadCloser
	err := database.InTransaction(ctx, f.db, func(ctx context.Context) error {
		role, err := f.role(ctx, a)
		if err != nil {
			return err
		}
		doc, err := f.lockedDocument(ctx, a, id)
		if err != nil {
			return err
		}
		file, err = f.one(ctx, a, role, id)
		if err != nil {
			return err
		}
		reader, err = f.store.Open(ctx, doc.StorageKey)
		return err
	})
	if err != nil && reader != nil {
		_ = reader.Close()
		reader = nil
	}
	return file, reader, err
}

func (f *WorkspaceFiles) Share(ctx context.Context, a FileActor, id string, dest FileScope) (WorkspaceFile, error) {
	return f.changeShare(ctx, a, id, dest, false)
}

func (f *WorkspaceFiles) Unshare(ctx context.Context, a FileActor, id string, dest FileScope) error {
	_, err := f.changeShare(ctx, a, id, dest, true)
	return err
}

func (f *WorkspaceFiles) changeShare(ctx context.Context, a FileActor, id string, dest FileScope, remove bool) (WorkspaceFile, error) {
	if !dest.valid() || !canonicalFileID(id) {
		return WorkspaceFile{}, ErrInvalidFile
	}
	var file WorkspaceFile
	err := database.InTransaction(ctx, f.db, func(ctx context.Context) error {
		role, err := f.role(ctx, a)
		if err != nil {
			return err
		}
		if role == "viewer" {
			return ErrFileForbidden
		}
		doc, err := f.lockedDocument(ctx, a, id)
		if err != nil {
			return err
		}
		authorized, err := f.one(ctx, a, role, id)
		if err != nil {
			return err
		}
		if !authorized.CanShare {
			return ErrFileForbidden
		}
		original := FileScope{Type: doc.EntityType, ID: doc.EntityID}
		if err = f.lockDestination(ctx, a, original); err != nil {
			return err
		}
		if original.Type == dest.Type && original.ID == dest.ID {
			if remove {
				return ErrInvalidFile
			}
			file = authorized
			return nil
		}
		if err = f.lockDestination(ctx, a, dest); err != nil {
			return err
		}
		links, err := database.TenantTable(database.Session(ctx, f.db), a.Schema, "workspace_file_shares")
		if err != nil {
			return err
		}
		var result *gorm.DB
		action := "file_shared"
		if remove {
			action = "file_unshared"
			result = links.Where("tenant_id=? AND document_id=? AND scope_type=? AND scope_id=?", a.TenantID, id, dest.Type, dest.ID).Delete(&map[string]any{})
		} else {
			result = links.Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{"tenant_id": a.TenantID, "document_id": id, "scope_type": dest.Type, "scope_id": dest.ID, "shared_by": a.UserID})
		}
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 0 {
			metadata, err := json.Marshal(map[string]string{"scope_type": dest.Type, "scope_id": dest.ID})
			if err != nil {
				return err
			}
			err = database.Session(ctx, f.db).Create(&models.TenantAuditEvent{TenantID: a.TenantID, ActorUserID: &a.UserID, Action: action, TargetType: "file", TargetID: id, Metadata: metadata}).Error
			if err != nil {
				return err
			}
		}

		file, err = f.one(ctx, a, role, id)
		return err
	})
	return file, err
}

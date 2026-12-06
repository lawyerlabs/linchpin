package contacts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GORMRepository implements Repository using GORM
type GORMRepository struct {
	db *gorm.DB
}

// NewGORMRepository creates a new GORM repository
func NewGORMRepository(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

func (r *GORMRepository) tenantTable(ctx context.Context, schemaName, tableName string) (*gorm.DB, error) {
	if r.db == nil {
		return nil, fmt.Errorf("contacts repository database is not configured")
	}
	db, err := database.TenantTable(r.db.WithContext(ctx), schemaName, tableName)
	if err != nil {
		return nil, err
	}
	return db, nil
}

// Create inserts a new contact
func (r *GORMRepository) Create(ctx context.Context, schemaName string, contact *Contact) error {
	db, err := r.tenantTable(ctx, schemaName, "contacts")
	if err != nil {
		return err
	}
	return db.Create(contact).Error
}

// GetByID retrieves a contact by ID
func (r *GORMRepository) GetByID(ctx context.Context, schemaName, tenantID, contactID string) (*Contact, error) {
	db, err := r.tenantTable(ctx, schemaName, "contacts")
	if err != nil {
		return nil, err
	}

	var contact Contact
	err = db.Where("id = ? AND tenant_id = ?", contactID, tenantID).First(&contact).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrContactNotFound
	}
	if err != nil {
		return nil, err
	}

	return &contact, nil
}

// List retrieves contacts with optional filtering
func (r *GORMRepository) List(ctx context.Context, schemaName, tenantID string, filter *ContactFilter) ([]Contact, error) {
	db, err := r.tenantTable(ctx, schemaName, "contacts")
	if err != nil {
		return nil, err
	}

	query := db.Where("tenant_id = ?", tenantID)

	if filter != nil {
		if filter.ContactType != "" {
			query = query.Where("contact_type = ?", filter.ContactType)
		}
		if filter.ActiveOnly {
			query = query.Where("is_active = ?", true)
		}
		if filter.Search != "" {
			searchPattern := database.ContainsPattern(filter.Search)
			query = query.Where("name ILIKE ? OR code ILIKE ? OR email ILIKE ?",
				searchPattern, searchPattern, searchPattern)
		}
	}

	var contacts []Contact
	err = query.Order("name").Find(&contacts).Error
	if err != nil {
		return nil, err
	}

	return contacts, nil
}

// Update updates a contact
func (r *GORMRepository) Update(ctx context.Context, schemaName string, contact *Contact, writeTags bool) error {
	db, err := r.tenantTable(ctx, schemaName, "contacts")
	if err != nil {
		return err
	}

	contact.UpdatedAt = time.Now()
	update := map[string]any{
		"name":          contact.Name,
		"reg_code":      contact.RegCode,
		"email":         contact.Email,
		"phone":         contact.Phone,
		"address_line1": contact.AddressLine1,
		"address_line2": contact.AddressLine2,
		"city":          contact.City,
		"postal_code":   contact.PostalCode,
		"country_code":  contact.CountryCode,
		"is_active":     contact.IsActive,
		"notes":         contact.Notes,
		"updated_at":    contact.UpdatedAt,
	}
	// Omitted tags stay as stored, so a stale read never overwrites a concurrent tag change.
	if writeTags {
		if contact.Tags == nil {
			contact.Tags = pq.StringArray{}
		}
		update["tags"] = contact.Tags
	}
	result := db.Where("id = ? AND tenant_id = ?", contact.ID, contact.TenantID).Updates(update)

	return result.Error
}

// Delete soft-deletes a contact
func (r *GORMRepository) Delete(ctx context.Context, schemaName, tenantID, contactID string) error {
	db, err := r.tenantTable(ctx, schemaName, "contacts")
	if err != nil {
		return err
	}

	result := db.Where("id = ? AND tenant_id = ?", contactID, tenantID).
		Updates(map[string]interface{}{
			"is_active":  false,
			"updated_at": time.Now(),
		})

	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrContactNotFound
	}

	return nil
}

func (r *GORMRepository) CreateMatter(ctx context.Context, schema string, matter *Matter) error {
	db, err := r.tenantTable(ctx, schema, "contacts")
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		contactsDB, err := database.TenantTable(tx, schema, "contacts")
		if err != nil {
			return err
		}
		var contact Contact
		err = contactsDB.Select("id").Clauses(clause.Locking{Strength: "SHARE"}).
			Where("tenant_id = ? AND id = ? AND is_active AND contact_type IN ?", matter.TenantID, matter.ContactID, []ContactType{ContactTypeCustomer, ContactTypeBoth}).Take(&contact).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrMatterClient
		}
		if err != nil {
			return err
		}
		mattersDB, err := database.TenantTable(tx, schema, "matters")
		if err != nil {
			return err
		}
		return mattersDB.Create(matter).Error
	})
}

func (r *GORMRepository) ListMatters(ctx context.Context, schema, tenantID, contactID string) ([]Matter, error) {
	table, err := r.tenantTable(ctx, schema, "matters")
	if err != nil {
		return nil, err
	}
	var matters []Matter
	err = table.Where("tenant_id = ? AND contact_id = ?", tenantID, contactID).Order("name, id").Find(&matters).Error
	return matters, err
}

func (r *GORMRepository) GetMatter(ctx context.Context, schema, tenantID, matterID string) (*Matter, error) {
	table, err := r.tenantTable(ctx, schema, "matters")
	if err != nil {
		return nil, err
	}
	var matter Matter
	err = table.Where("tenant_id = ? AND id = ?", tenantID, matterID).Take(&matter).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrMatterNotFound
	}
	if err != nil {
		return nil, err
	}
	return &matter, nil
}

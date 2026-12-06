package contacts

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// ErrSampleExists is returned when the firm already has a sample matter.
var ErrSampleExists = errors.New("this firm already has a sample matter")

// CreateSample adds a placeholder client and matter, both tagged SampleTag, in the
// caller's transaction. The matter takes the firm's primary practice area.
func (r *GORMRepository) CreateSample(ctx context.Context, schema, tenantID, actor string) (*Matter, error) {
	db := database.Session(ctx, r.db)
	// One sample per firm, even when two requests race.
	if err := database.Session(ctx, r.db).Exec("SELECT pg_advisory_xact_lock(hashtext('sample:' || ?))", tenantID).Error; err != nil {
		return nil, err
	}
	matters, err := database.TenantTable(db, schema, "matters")
	if err != nil {
		return nil, err
	}
	var exists bool
	if err := matters.Select("count(*) > 0").Where("tenant_id=? AND ?=ANY(tags)", tenantID, SampleTag).Scan(&exists).Error; err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrSampleExists
	}
	var area *string
	if err := db.Table("public.tenants").Select("NULLIF(settings->>'primary_practice_area','')").Where("id=?", tenantID).Scan(&area).Error; err != nil {
		return nil, err
	}
	now := time.Now()
	client := &Contact{ID: uuid.NewString(), TenantID: tenantID, Name: "Sample Client", ContactType: ContactTypeCustomer,
		CountryCode: "CA", IsActive: true, Tags: []string{SampleTag}, CreatedAt: now, UpdatedAt: now,
		Notes: "Placeholder client for exploring Linchpin. It cannot be invoiced."}
	contactsTable, err := database.TenantTable(db, schema, "contacts")
	if err != nil {
		return nil, err
	}
	if err := contactsTable.Create(client).Error; err != nil {
		return nil, err
	}
	matter := &Matter{ID: uuid.NewString(), TenantID: tenantID, ContactID: client.ID, Name: "Sample matter", ResponsibleLawyerID: &actor, Tags: []string{SampleTag}}
	// Each statement needs a fresh table handle; a reused one carries earlier clauses.
	if matters, err = database.TenantTable(db, schema, "matters"); err != nil {
		return nil, err
	}
	if err := matters.Create(matter).Error; err != nil {
		return nil, err
	}
	if area != nil {
		if matters, err = database.TenantTable(db, schema, "matters"); err != nil {
			return nil, err
		}
		if err := matters.Where("tenant_id=? AND id=?", tenantID, matter.ID).Update("practice_area", *area).Error; err != nil {
			return nil, err
		}
	}
	return matter, nil
}

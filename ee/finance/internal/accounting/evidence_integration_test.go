//go:build integration

package accounting

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

// seedMatter inserts a contact and a matter bound to it. restricted controls the core visibility flag.
func (f *financeFixture) seedMatter(t *testing.T, restricted bool) string {
	t.Helper()
	contactID, matterID := uuid.NewString(), uuid.NewString()
	_, err := f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.contacts (id, tenant_id, name, contact_type) VALUES ($1,$2,'Client','CUSTOMER')`, f.schema),
		contactID, f.tenantID)
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.matters (id, tenant_id, contact_id, name, restricted) VALUES ($1,$2,$3,'Matter',$4)`, f.schema),
		matterID, f.tenantID, contactID, restricted)
	require.NoError(t, err)
	return matterID
}

// seedMatterDocument inserts a document bound to a matter and returns its ID.
func (f *financeFixture) seedMatterDocument(t *testing.T, matterID string) string {
	t.Helper()
	docID := uuid.NewString()
	_, err := f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.documents
		(id, tenant_id, entity_type, entity_id, document_type, file_name, content_type, file_size, storage_key, review_status, uploaded_by, lifecycle_status)
		VALUES ($1,$2,'matter',$3,'supporting_document','f.pdf','application/pdf',1,$4,'APPROVED',$5,'ACTIVE')`, f.schema),
		docID, f.tenantID, matterID, "k-"+docID, f.ownerID)
	require.NoError(t, err)
	return docID
}

// addMatterGrant grants userID access to a restricted matter.
func (f *financeFixture) addMatterGrant(t *testing.T, matterID, userID string) {
	t.Helper()
	_, err := f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.matter_access (tenant_id, matter_id, user_id) VALUES ($1,$2,$3)`, f.schema),
		f.tenantID, matterID, userID)
	require.NoError(t, err)
}

// memberWithRole adds a new tenant user with the given role and returns the user ID.
func (f *financeFixture) memberWithRole(t *testing.T, role string) string {
	t.Helper()
	id := testutil.CreateTestUser(t, f.pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, f.pool, f.tenantID, id, role)
	return id
}

func TestFinanceAttachEvidenceRequiresWritableMatter(t *testing.T) {
	f := newFinanceFixture(t)
	matterID := f.seedMatter(t, false)
	docID := f.seedMatterDocument(t, matterID)
	entry := f.draft(t, date(2026, 1, 10), "100.00", false)

	// The owner (writable) attaches; the link is recorded with the matter.
	link, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID)
	require.NoError(t, err)
	require.Equal(t, matterID, link.MatterID)

	// A viewer cannot attach, even to a shared matter.
	viewer := f.memberWithRole(t, "viewer")
	_, err = f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, viewer, entry.ID, docID)
	require.ErrorIs(t, err, contacts.ErrMatterNotFound)
}

func TestFinanceEvidenceRestrictedMatterHiddenFromUngrantedUser(t *testing.T) {
	f := newFinanceFixture(t)
	matterID := f.seedMatter(t, true)
	docID := f.seedMatterDocument(t, matterID)
	entry := f.draft(t, date(2026, 1, 10), "100.00", false)
	_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID)
	require.NoError(t, err)

	// The owner (role owner) sees restricted matters regardless of grants.
	ownerView, err := f.svc.ListEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID)
	require.NoError(t, err)
	require.Len(t, ownerView, 1)

	// A plain user without a grant must not see the entry, so its links are not even listable.
	user := f.memberWithRole(t, "accountant")
	_, err = f.svc.ListEvidence(t.Context(), f.schema, f.tenantID, user, entry.ID)
	require.ErrorIs(t, err, ErrNotFound)

	// A granted user sees it.
	granted := f.memberWithRole(t, "accountant")
	f.addMatterGrant(t, matterID, granted)
	grantedView, err := f.svc.ListEvidence(t.Context(), f.schema, f.tenantID, granted, entry.ID)
	require.NoError(t, err)
	require.Len(t, grantedView, 1)
}

func TestFinanceEvidenceDetachRemovesLinkBeforePost(t *testing.T) {
	f := newFinanceFixture(t)
	matterID := f.seedMatter(t, false)
	docID := f.seedMatterDocument(t, matterID)
	entry := f.draft(t, date(2026, 1, 10), "100.00", true)
	_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID)
	require.NoError(t, err)

	require.NoError(t, f.svc.DetachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID))
	// With the only approved link removed, a requires-evidence entry cannot post.
	require.ErrorIs(t, f.post(t, entry.ID), ErrEvidenceNotApproved)
}

func TestFinanceEvidenceRejectsTaskBoundDocument(t *testing.T) {
	f := newFinanceFixture(t)
	docID, taskID := uuid.NewString(), uuid.NewString()
	_, err := f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.documents
		(id, tenant_id, entity_type, entity_id, document_type, file_name, content_type, file_size, storage_key, review_status, uploaded_by, lifecycle_status)
		VALUES ($1,$2,'task',$3,'supporting_document','f.pdf','application/pdf',1,$4,'APPROVED',$5,'ACTIVE')`, f.schema),
		docID, f.tenantID, taskID, "k-"+docID, f.ownerID)
	require.NoError(t, err)
	entry := f.draft(t, date(2026, 1, 10), "100.00", false)
	_, err = f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID)
	require.ErrorIs(t, err, ErrUnsupportedEvidenceEntity)
}

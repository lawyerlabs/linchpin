//go:build ee && integration

package finance

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// seedEvidenceDocument inserts a matter and an ACTIVE, APPROVED document of entityType; it returns the document ID.
func (e *ledgerEnv) seedEvidenceDocument(t *testing.T, entityType string) string {
	t.Helper()
	db := e.db
	contactID, matterID, docID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	require.NoError(t, db.Exec(fmt.Sprintf(`INSERT INTO %s.contacts (id, tenant_id, name, contact_type) VALUES (?,?,'Client','CUSTOMER')`, e.schema), contactID, e.tenant.ID).Error)
	require.NoError(t, db.Exec(fmt.Sprintf(`INSERT INTO %s.matters (id, tenant_id, contact_id, name, restricted) VALUES (?,?,?,'Matter',false)`, e.schema), matterID, e.tenant.ID, contactID).Error)
	require.NoError(t, db.Exec(fmt.Sprintf(`INSERT INTO %s.documents
		(id, tenant_id, entity_type, entity_id, document_type, file_name, content_type, file_size, storage_key, review_status, uploaded_by, lifecycle_status)
		VALUES (?,?,?,?,'supporting_document','f.pdf','application/pdf',1,?,'APPROVED',?,'ACTIVE')`, e.schema),
		docID, e.tenant.ID, entityType, matterID, "k-"+docID, e.user).Error)
	return docID
}

func TestEvidenceAttachListDetachRoundTrip(t *testing.T) {
	e := newLedgerEnv(t)
	entryID := e.createEntry("2026-03-01", "100.00")
	docID := e.seedEvidenceDocument(t, "matter")

	status, body := e.do(http.MethodPost, "/journal-entries/"+entryID+"/evidence", fmt.Sprintf(`{"document_id":%q}`, docID))
	require.Equal(t, http.StatusCreated, status, string(body))

	status, body = e.do(http.MethodGet, "/journal-entries/"+entryID+"/evidence", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), docID)

	status, body = e.do(http.MethodDelete, "/journal-entries/"+entryID+"/evidence/"+docID, "")
	require.Equal(t, http.StatusNoContent, status, string(body))
	require.Empty(t, body)

	status, body = e.do(http.MethodGet, "/journal-entries/"+entryID+"/evidence", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), docID)
}

func TestEvidenceRejectsBadIDsAndBody(t *testing.T) {
	e := newLedgerEnv(t)
	entryID := e.createEntry("2026-03-01", "100.00")

	status, _ := e.do(http.MethodGet, "/journal-entries/not-a-uuid/evidence", "")
	require.Equal(t, http.StatusBadRequest, status)

	status, _ = e.do(http.MethodPost, "/journal-entries/"+entryID+"/evidence", `{"document_id":"nope"}`)
	require.Equal(t, http.StatusBadRequest, status)

	status, _ = e.do(http.MethodPost, "/journal-entries/"+entryID+"/evidence", `{"document_id":"`+uuid.NewString()+`"} trailing`)
	require.Equal(t, http.StatusBadRequest, status)
}

func TestEvidenceUnknownDocumentIsNotFound(t *testing.T) {
	e := newLedgerEnv(t)
	entryID := e.createEntry("2026-03-01", "100.00")
	status, body := e.do(http.MethodPost, "/journal-entries/"+entryID+"/evidence", fmt.Sprintf(`{"document_id":%q}`, uuid.NewString()))
	require.Equal(t, http.StatusNotFound, status, string(body))
}

func TestEvidenceTaskBoundDocumentIsBadRequest(t *testing.T) {
	e := newLedgerEnv(t)
	entryID := e.createEntry("2026-03-01", "100.00")
	docID := e.seedEvidenceDocument(t, "task")
	status, body := e.do(http.MethodPost, "/journal-entries/"+entryID+"/evidence", fmt.Sprintf(`{"document_id":%q}`, docID))
	require.Equal(t, http.StatusBadRequest, status, string(body))
}

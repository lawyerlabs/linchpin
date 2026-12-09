package finance

import (
	"net/http"
)

// The domain checks matter access, locks and visibility; handlers only parse IDs and delegate.

func listJournalEvidence(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	entryID, err := pathUUID(r, "entryID")
	if err != nil {
		return 0, nil, err
	}
	links, err := c.svc.ListEvidence(r.Context(), c.schema, c.tenantID, c.userID, entryID)
	return http.StatusOK, links, err
}

// evidenceBody carries the document to attach to the entry.
type evidenceBody struct {
	DocumentID string `json:"document_id"`
}

func attachJournalEvidence(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	entryID, err := pathUUID(r, "entryID")
	if err != nil {
		return 0, nil, err
	}
	var body evidenceBody
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	documentID, err := parseUUID("document_id", body.DocumentID)
	if err != nil {
		return 0, nil, err
	}
	link, err := c.svc.AttachEvidence(r.Context(), c.schema, c.tenantID, c.userID, entryID, documentID)
	return http.StatusCreated, link, err
}

func detachJournalEvidence(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	entryID, err := pathUUID(r, "entryID")
	if err != nil {
		return 0, nil, err
	}
	documentID, err := pathUUID(r, "documentID")
	if err != nil {
		return 0, nil, err
	}
	if err := c.svc.DetachEvidence(r.Context(), c.schema, c.tenantID, c.userID, entryID, documentID); err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}

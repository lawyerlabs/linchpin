package main

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"

	"github.com/lawyerlabs/linchpin/internal/tasks"
)

// SearchResults groups universal-search suggestions by type.
type SearchResults struct {
	Matters  []contacts.MatterSearchResult `json:"matters"`
	Contacts []ContactSearchResult         `json:"contacts"`
	Tasks    []TaskSearchResult            `json:"tasks"`
}

type TaskSearchResult struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	MatterID   string `json:"matter_id"`
	MatterName string `json:"matter_name"`
	ClientName string `json:"client_name"`
}

type ContactSearchResult struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	ContactType contacts.ContactType `json:"contact_type"`
	Email       string               `json:"email,omitempty"`
}

// shortcut: list filters load every match before truncating; push a LIMIT into the repositories if tenants outgrow this.
const searchGroupLimit = 10

// Search returns workspace suggestions the acting user may see.
// @Summary Universal workspace search
// @Tags Search
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param q query string true "Search text"
// @Success 200 {object} SearchResults
// @Router /tenants/{tenantID}/search [get]
func (h *Handlers) Search(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}
	tenantID := chi.URLParam(r, "tenantID")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) > 200 {
		respondError(w, http.StatusBadRequest, "Search text is too long")
		return
	}
	results := SearchResults{Matters: []contacts.MatterSearchResult{}, Contacts: []ContactSearchResult{}, Tasks: []TaskSearchResult{}}
	if q == "" {
		respondJSON(w, http.StatusOK, results)
		return
	}
	ctx, schema := r.Context(), h.getSchemaName(r.Context(), tenantID)
	matters, err := h.contactsService.SearchMatters(ctx, tenantID, schema, claims.UserID, q)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Search failed")
		return
	}
	results.Matters = append(results.Matters, matters...)

	found, err := h.contactsService.List(ctx, tenantID, schema, &contacts.ContactFilter{ActiveOnly: true, Search: q})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Search failed")
		return
	}
	names := map[string]string{}
	for _, c := range found {
		names[c.ID] = c.Name
		if len(results.Contacts) < searchGroupLimit {
			results.Contacts = append(results.Contacts, ContactSearchResult{ID: c.ID, Name: c.Name, ContactType: c.ContactType, Email: c.Email})
		}
	}

	// Task list applies the same matter visibility and restricted-matter rules before search and limit.
	page, err := h.taskSearch.List(ctx, tasks.Scope{Schema: schema, Tenant: tenantID, Actor: claims.UserID}, tasks.Filter{Search: q, Limit: searchGroupLimit})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Search failed")
		return
	}
	matterByID := map[string]*contacts.Matter{}
	for _, t := range page.Items {
		matter, ok := matterByID[t.MatterID]
		if !ok {
			// shortcut: one matter and client lookup per distinct matter (max 10); batch if search latency matters.
			matter, err = h.contactsService.GetVisibleMatter(ctx, tenantID, schema, t.MatterID, claims.UserID)
			if err != nil {
				respondError(w, http.StatusInternalServerError, "Search failed")
				return
			}
			matterByID[t.MatterID] = matter
		}
		client, err := h.contactsService.GetByID(ctx, tenantID, schema, matter.ContactID)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "Search failed")
			return
		}
		results.Tasks = append(results.Tasks, TaskSearchResult{ID: t.ID, Title: t.Title, MatterID: t.MatterID, MatterName: matter.Name, ClientName: client.Name})
	}
	respondJSON(w, http.StatusOK, results)
}

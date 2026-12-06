package main

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// aiAllowed is the one server-side check for the workspace AI off switch (ADR-012).
// It fails closed: an unreadable workspace allows no AI.
func (h *Handlers) aiAllowed(ctx context.Context, tenantID string) bool {
	t, err := h.tenantService.GetTenant(ctx, tenantID)
	return err == nil && t.Settings.AIOn()
}

func respondAIOff(w http.ResponseWriter) {
	respondError(w, http.StatusForbidden, "AI is turned off for this workspace")
}

// requireAIEnabled guards every tenant-scoped AI route.
func (h *Handlers) requireAIEnabled(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.aiAllowed(r.Context(), chi.URLParam(r, "tenantID")) {
			respondAIOff(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

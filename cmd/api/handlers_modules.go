package main

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

func registerModuleRoutes(r chi.Router, h *Handlers) {
	r.Get("/modules", h.listModules)
	for id, m := range modules.Installed {
		for _, route := range m.Routes {
			host := newModuleHost(h, id)
			var handler http.Handler = route.Handler(host)
			if route.Permission != "" {
				check, ok := modulePermissions[route.Permission]
				if !ok {
					panic("module " + id + " route " + route.Path + ": unknown permission " + string(route.Permission))
				}
				handler = h.RequireTenantPermission(check)(handler)
			}
			r.Method(route.Method, "/modules/"+id+route.Path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a, err := h.licensing.Access(r.Context(), chi.URLParam(r, "tenantID"), id)
				if err != nil {
					respondError(w, 503, "Module state unavailable")
					return
				}
				if !a.Read {
					http.NotFound(w, r)
					return
				}
				if r.Method != http.MethodGet && !a.Write {
					respondError(w, 403, "Module is read-only")
					return
				}
				handler.ServeHTTP(w, r)
			}))
		}
	}

	r.With(h.RequireTenantPermission(canManageSettings)).Put("/modules/{moduleID}", h.setModule)
}

// @Summary List installed modules and workspace access
// @Tags Modules
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Success 200 {array} object
// @Router /tenants/{tenantID}/modules [get]
func (h *Handlers) listModules(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")
	list := []map[string]any{}
	for id, m := range modules.Installed {
		a, err := h.licensing.Access(r.Context(), tenantID, id)
		if err != nil {
			respondError(w, 503, "Module state unavailable")
			return
		}
		// unlock is true only where email unlock can run: self-hosted, configured, and this is the assistant.
		unlock := id == modules.PerpetualModule && h.unlockAvailable()
		// activate is true where a paid module can be activated with a code on this install.
		activate := id != modules.PerpetualModule && h.activationAvailable()
		list = append(list, map[string]any{"id": id, "version": m.Version, "access": a, "managed": h.licensing != nil, "unlock": unlock, "activate": activate, "capabilities": m.Capabilities, "navigation": m.Navigation, "permissions": m.Permissions})
	}
	respondJSON(w, 200, list)
}

type moduleActivation struct {
	Enabled *bool `json:"enabled"`
}

// @Summary Enable or disable a purchased workspace module
// @Tags Modules
// @Security BearerAuth
// @Accept json
// @Param tenantID path string true "Workspace ID"
// @Param moduleID path string true "Module ID"
// @Param request body moduleActivation true "Workspace activation"
// @Success 204 "Activation updated"
// @Router /tenants/{tenantID}/modules/{moduleID} [put]
func (h *Handlers) setModule(w http.ResponseWriter, r *http.Request) {
	if h.licensing == nil {
		http.NotFound(w, r)
		return
	}
	var req moduleActivation
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		respondError(w, 400, "enabled is required")
		return
	}
	claims, _ := auth.GetClaims(r.Context())
	if err := h.licensing.Enable(r.Context(), chi.URLParam(r, "tenantID"), chi.URLParam(r, "moduleID"), claims.UserID, *req.Enabled); err != nil {
		switch {
		case errors.Is(err, modules.ErrUnknownModule):
			http.NotFound(w, r)
		case errors.Is(err, modules.ErrModuleAdminRequired):
			respondError(w, 403, "Workspace owner or admin required")
		case errors.Is(err, modules.ErrNoEntitlement):
			respondError(w, 403, "No current workspace entitlement")
		case errors.Is(err, modules.ErrNoCredential):
			respondError(w, 403, "This module needs an installation credential")
		default:
			respondError(w, 503, "Module licensing unavailable")
		}
		return
	}
	w.WriteHeader(204)
}

func canManageSettings(p tenant.RolePermissions) bool { return p.CanManageSettings }

// modulePermissions holds the values allowed in moduleapi.Route.Permission.
var modulePermissions = map[moduleapi.Permission]func(tenant.RolePermissions) bool{
	moduleapi.PermManageUsers:    func(p tenant.RolePermissions) bool { return p.CanManageUsers },
	moduleapi.PermManageSettings: canManageSettings,
	moduleapi.PermCreateEntries:  canCreateEntriesRule,
	moduleapi.PermApproveEntries: canApproveEntriesRule,
	moduleapi.PermViewReports:    canViewReportsRule,
	moduleapi.PermManageContacts: func(p tenant.RolePermissions) bool { return p.CanManageContacts },
}

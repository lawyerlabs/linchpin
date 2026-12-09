//go:build ee

package main

import (
	"context"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

func (a moduleHostAI) financeSession(ctx context.Context) (*auth.Claims, error) {
	claims, err := a.h.hostClaims(ctx, true, true, false)
	if err != nil {
		return nil, err
	}
	if _, ok := modules.Installed[aiModuleID]; !ok || a.h.licensing == nil {
		return nil, moduleapi.ErrNotFound
	}
	access, err := a.h.licensing.Access(ctx, claims.TenantID, aiModuleID)
	if err != nil || !access.Write {
		return nil, moduleapi.ErrNotFound
	}
	workspace, err := a.h.tenantService.GetTenant(ctx, claims.TenantID)
	if err != nil || !workspace.Settings.ChatAgentOn(ai.MatterAssistant) {
		return nil, moduleapi.ErrNotFound
	}
	if !workspace.Settings.FinanceAssistantProvider {
		return nil, moduleapi.ErrFinanceSharingOff
	}
	return claims, nil
}

func (a moduleHostAI) CheckFinanceAssistant(ctx context.Context, propose bool) error {
	claims, err := a.financeSession(ctx)
	if err != nil {
		return err
	}
	_, err = financeAccess(a.h.moduleDB.WithContext(ctx), a.h, claims, false)
	if err != nil {
		return moduleapi.ErrNotFound
	}
	if propose {
		access, err := a.h.licensing.Access(ctx, claims.TenantID, financeAssistantModule)
		if err != nil || !access.Write {
			return moduleapi.ErrNotFound
		}
		role, err := a.h.tenantService.GetUserRole(ctx, claims.TenantID, claims.UserID)
		if err != nil || !canCreateEntriesRule(tenant.GetRolePermissions(role)) {
			return moduleapi.ErrNotFound
		}
	}
	return nil
}

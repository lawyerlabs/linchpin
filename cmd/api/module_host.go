package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

type moduleHost struct {
	h  *Handlers
	id string
}

func (host moduleHost) Transaction(ctx context.Context, fn func(moduleapi.Transaction) error) error {
	if job := host.jobTransaction(ctx); job != nil {
		return fn(job)
	}
	claims, ok := auth.GetClaims(ctx)
	if !ok || claims.TenantID == "" {
		return errors.New("authenticated workspace required")
	}
	return host.h.moduleDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Bind every repository to the same transaction, including evidence and audit reads.
		h := *host.h
		h.moduleDB = tx
		h.tenantService = tenant.NewServiceWithRepository(tenant.NewGORMRepository(tx))
		t, err := h.tenantService.GetTenant(ctx, claims.TenantID)
		if err != nil {
			return err
		}
		role, err := h.tenantService.GetUserRole(ctx, t.ID, claims.UserID)
		if err != nil {
			return err
		}
		ttx := &moduleTx{ctx, &h, t.ID, t.SchemaName, claims.UserID, host.id, tenant.GetRolePermissions(role)}
		if err := ttx.requireWrite(host.id); err != nil {
			return err
		}
		return fn(ttx)
	})
}

type moduleTx struct {
	ctx                              context.Context
	h                                *Handlers
	workspace, schema, actor, module string
	permissions                      tenant.RolePermissions
}

func (t *moduleTx) requireWrite(id string) error {
	if _, ok := modules.Installed[id]; !ok {
		return errors.New("module unavailable")
	}
	if t.h.licensing == nil {
		return nil
	}
	enabled, receipt, err := database.LockModuleAccess(t.h.moduleDB, t.workspace, id)
	if err != nil {
		return err
	}
	a, err := t.h.licensing.ReceiptAccess(t.workspace, id, enabled, receipt)
	if err != nil {
		return err
	}
	if !a.Write {
		return errors.New("module write unavailable")
	}
	return nil
}

// Duplicate operation IDs abort the transaction, including any journal or audit writes.
func (t *moduleTx) SaveOperationResult(id string, result json.RawMessage) error {
	if id == "" || !json.Valid(result) {
		return errors.New("operation ID and JSON result required")
	}
	return database.SaveModuleOperation(t.h.moduleDB, t.workspace, t.module, id, result)
}

func (t *moduleTx) Audit(action, targetType, targetID string, metadata map[string]string) error {
	return t.h.tenantService.RecordTenantAuditEvent(t.ctx, &tenant.TenantAuditEvent{ID: uuid.NewString(), TenantID: t.workspace, ActorUserID: t.actor, Action: t.module + "." + action, TargetType: targetType, TargetID: targetID, Metadata: metadata})
}

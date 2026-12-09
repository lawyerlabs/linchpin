//go:build ee

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

// maxGroupFirms bounds one group's members, so a request cannot make the host check unbounded firms.
const maxGroupFirms = 50

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

func isOwner(role string) bool { return role == tenant.RoleOwner }

// groupUser returns the caller. Groups reach firms other than the one in the URL, so only an
// interactive session may use them: a workspace API token or agent token stays in its own firm.
func groupUser(ctx context.Context) (string, error) {
	claims, ok := auth.GetClaims(ctx)
	if !ok || claims.UserID == "" {
		return "", moduleapi.ErrWorkspaceRequired
	}
	if claims.TokenKind != auth.TokenKindAccessToken {
		return "", finance.ErrGroupAccess
	}
	return claims.UserID, nil
}

// groupAccess loads the group and checks the caller is a live owner in every member firm, with
// the same checks and, when write is set, the same row locks as the ledger transactions. Every
// refusal, including a missing group, is finance.ErrGroupAccess so no firm is revealed.
func (host financeHost) groupAccess(tx *gorm.DB, userID, groupID string, write bool) (finance.Group, error) {
	row, err := database.LockReportingGroup(tx, groupID, write)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return finance.Group{}, finance.ErrGroupAccess
	}
	if err != nil {
		return finance.Group{}, err
	}
	if len(row.FirmIDs) < 2 {
		return finance.Group{}, finance.ErrGroupAccess
	}
	firms, err := host.ownedFirms(tx, userID, row.FirmIDs, write)
	if err != nil {
		return finance.Group{}, err
	}
	return finance.Group{ID: row.ID, Name: row.Name, ReportingCurrency: row.ReportingCurrency, Firms: firms, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, nil
}

// ownedFirms checks each firm in order and returns them with schema and base currency.
func (host financeHost) ownedFirms(tx *gorm.DB, userID string, firmIDs []string, write bool) ([]finance.GroupFirm, error) {
	firms := make([]finance.GroupFirm, 0, len(firmIDs))
	for _, id := range firmIDs {
		schema, err := firmAccess(tx, host.h, id, userID, write, isOwner)
		if err != nil {
			return nil, finance.ErrGroupAccess
		}
		currency, err := database.FinanceBaseCurrency(tx, schema, id)
		if err != nil {
			return nil, err
		}
		firms = append(firms, finance.GroupFirm{TenantID: id, Schema: schema, BaseCurrency: strings.TrimSpace(currency)})
	}
	return firms, nil
}

func (host financeHost) readGroupTx(ctx context.Context, fn func(tx *gorm.DB, userID string) error) error {
	userID, err := groupUser(ctx)
	if err != nil {
		return err
	}
	// One snapshot for the access checks and every firm's report.
	return host.h.moduleDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(tx, userID)
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
}

func (host financeHost) writeGroupTx(ctx context.Context, fn func(tx *gorm.DB, userID string) error) error {
	userID, err := groupUser(ctx)
	if err != nil {
		return err
	}
	return host.h.moduleDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(tx, userID)
	})
}

// ReadGroup runs fn with the member firms in one read-only, repeatable-read transaction.
func (host financeHost) ReadGroup(ctx context.Context, groupID string, fn func(*gorm.DB, []finance.GroupFirm) error) error {
	return host.readGroupTx(ctx, func(tx *gorm.DB, userID string) error {
		g, err := host.groupAccess(tx, userID, groupID, false)
		if err != nil {
			return err
		}
		return fn(tx, g.Firms)
	})
}

// WriteGroup runs fn with the member firms in one read-write transaction. It is for public,
// group-owned Finance configuration; member-ledger writes still use WriteLedger.
func (host financeHost) WriteGroup(ctx context.Context, groupID string, fn func(*gorm.DB, []finance.GroupFirm) error) error {
	return host.writeGroupTx(ctx, func(tx *gorm.DB, userID string) error {
		g, err := host.groupAccess(tx, userID, groupID, true)
		if err != nil {
			return err
		}
		return fn(tx, g.Firms)
	})
}

func (host financeHost) GetGroup(ctx context.Context, groupID string) (finance.Group, error) {
	var g finance.Group
	err := host.readGroupTx(ctx, func(tx *gorm.DB, userID string) (err error) {
		g, err = host.groupAccess(tx, userID, groupID, false)
		return err
	})
	return g, err
}

// ListGroups omits any group where the caller is not, right now, an owner of every member firm.
func (host financeHost) ListGroups(ctx context.Context) ([]finance.Group, error) {
	out := []finance.Group{}
	err := host.readGroupTx(ctx, func(tx *gorm.DB, userID string) error {
		ids, err := database.ReportingGroupCandidates(tx, userID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			g, err := host.groupAccess(tx, userID, id, false)
			if errors.Is(err, finance.ErrGroupAccess) {
				continue
			}
			if err != nil {
				return err
			}
			out = append(out, g)
		}
		return nil
	})
	return out, err
}

func (host financeHost) CreateGroup(ctx context.Context, in finance.GroupInput) (finance.Group, error) {
	name, err := groupName(in.Name)
	if err != nil {
		return finance.Group{}, err
	}
	currency := strings.ToUpper(strings.TrimSpace(in.ReportingCurrency))
	if !currencyPattern.MatchString(currency) {
		return finance.Group{}, fmt.Errorf("%w: reporting_currency must be a three-letter ISO code", finance.ErrGroupInvalid)
	}
	firms, err := groupFirmIDs(in.FirmIDs)
	if err != nil {
		return finance.Group{}, err
	}
	var g finance.Group
	err = host.writeGroupTx(ctx, func(tx *gorm.DB, userID string) error {
		if _, err := host.ownedFirms(tx, userID, firms, true); err != nil {
			return err
		}
		id, err := database.CreateReportingGroup(tx, name, currency, userID, firms)
		if err != nil {
			return err
		}
		g, err = host.groupAccess(tx, userID, id, true)
		return err
	})
	return g, err
}

func (host financeHost) UpdateGroup(ctx context.Context, groupID string, in finance.GroupChange) (finance.Group, error) {
	if in.Name == nil && in.FirmIDs == nil {
		return finance.Group{}, fmt.Errorf("%w: supply name or firm_ids", finance.ErrGroupInvalid)
	}
	var name *string
	if in.Name != nil {
		n, err := groupName(*in.Name)
		if err != nil {
			return finance.Group{}, err
		}
		name = &n
	}
	var firms []string
	if in.FirmIDs != nil {
		var err error
		if firms, err = groupFirmIDs(in.FirmIDs); err != nil {
			return finance.Group{}, err
		}
	}
	var g finance.Group
	err := host.writeGroupTx(ctx, func(tx *gorm.DB, userID string) error {
		// The caller must own every current firm and every new one.
		if _, err := host.groupAccess(tx, userID, groupID, true); err != nil {
			return err
		}
		if firms != nil {
			if _, err := host.ownedFirms(tx, userID, firms, true); err != nil {
				return err
			}
		}
		if err := database.UpdateReportingGroup(tx, groupID, name, firms); err != nil {
			return err
		}
		var err error
		g, err = host.groupAccess(tx, userID, groupID, true)
		return err
	})
	return g, err
}

func (host financeHost) DeleteGroup(ctx context.Context, groupID string) error {
	return host.writeGroupTx(ctx, func(tx *gorm.DB, userID string) error {
		if _, err := host.groupAccess(tx, userID, groupID, true); err != nil {
			return err
		}
		return database.DeleteReportingGroup(tx, groupID)
	})
}

// AuditGroupReport writes one entry in every member firm: user, group, report, cutoff and format.
// It records no amounts. Reads accept an expired receipt, so the check uses read access.
func (host financeHost) AuditGroupReport(ctx context.Context, groupID, report, cutoff, format string) error {
	return host.writeGroupTx(ctx, func(tx *gorm.DB, userID string) error {
		g, err := host.groupAccess(tx, userID, groupID, false)
		if err != nil {
			return err
		}
		audit := tenant.NewServiceWithRepository(tenant.NewGORMRepository(tx))
		for _, f := range g.Firms {
			if err := audit.RecordTenantAuditEvent(ctx, &tenant.TenantAuditEvent{
				ID: uuid.NewString(), TenantID: f.TenantID, ActorUserID: userID, CreatedAt: time.Now(),
				Action: finance.ID + ".group-report", TargetType: "finance_reporting_group", TargetID: g.ID,
				Metadata: map[string]string{"group_id": g.ID, "report": report, "cutoff": cutoff, "format": format},
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func groupName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > 255 {
		return "", fmt.Errorf("%w: name must be 1 to 255 characters", finance.ErrGroupInvalid)
	}
	return name, nil
}

// groupFirmIDs normalizes, deduplicates and sorts firm IDs. Sorting fixes the lock order.
func groupFirmIDs(raw []string) ([]string, error) {
	ids := make([]string, 0, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil {
			return nil, fmt.Errorf("%w: firm_ids must be UUIDs", finance.ErrGroupInvalid)
		}
		ids = append(ids, id.String())
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) < 2 || len(ids) > maxGroupFirms {
		return nil, fmt.Errorf("%w: a group needs 2 to %d distinct firms", finance.ErrGroupInvalid, maxGroupFirms)
	}
	return ids, nil
}

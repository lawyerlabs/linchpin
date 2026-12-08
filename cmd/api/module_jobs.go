package main

import (
	"context"
	"errors"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type moduleJobContextKey struct{}

func (host moduleHost) jobTransaction(ctx context.Context) *moduleTx {
	job, _ := ctx.Value(moduleJobContextKey{}).(*moduleTx)
	if job != nil && job.module == host.id {
		return job
	}
	return nil
}

func startModuleJobs(ctx context.Context, h *Handlers) func() {
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	if h != nil && h.moduleDB != nil && h.licensing != nil {
		for _, module := range modules.Installed {
			for _, job := range module.Jobs {
				workers.Go(func() {
					ticker := time.NewTicker(job.Every)
					defer ticker.Stop()
					for ctx.Err() == nil {
						runModuleJob(ctx, h, module.ID, job, time.Now())
						select {
						case <-ctx.Done():
							return
						case <-ticker.C:
						}
					}
				})
			}
		}
	}
	return func() { cancel(); workers.Wait() }
}

func runModuleJob(ctx context.Context, h *Handlers, module string, job moduleapi.Job, now time.Time) {
	// The job can encounter client and matter data in query arguments and database errors.
	db := h.moduleDB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	workspaces, err := database.ActiveModuleWorkspaces(db, module)
	if err != nil {
		if ctx.Err() == nil {
			log.Warn().Str("module", module).Str("job", job.Name).Msg("Scheduled module job could not list firms")
		}
		return
	}
	host := newModuleHost(h, module)
	for _, workspace := range workspaces {
		if ctx.Err() != nil {
			return
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			locked, err := database.LockModuleJob(tx, workspace, module, job.Name)
			if err != nil || !locked {
				return err
			}
			firm, err := database.LockTenantAccess(tx, workspace, true)
			if err != nil || !firm.IsActive {
				return err
			}
			enabled, receipt, err := database.LockModuleAccess(tx, workspace, module)
			if err != nil || !enabled {
				return err
			}
			access, err := h.licensing.ReceiptAccess(workspace, module, enabled, receipt)
			if err != nil || !access.Write {
				return err
			}
			if firm.SchemaName == "public" || database.ValidateIdentifier(firm.SchemaName) != nil {
				return errors.New("invalid firm schema")
			}
			zone := time.UTC
			if firm.Timezone == "Local" {
				return errors.New("firm timezone must be explicit")
			}
			if firm.Timezone != "" {
				zone, err = time.LoadLocation(firm.Timezone)
				if err != nil {
					return err
				}
			}
			year, month, day := now.In(zone).Date()
			actor, err := database.EnsureModuleJobActor(tx, workspace, module)
			if err != nil {
				return err
			}
			bound := *h
			bound.moduleDB = tx
			bound.tenantService = tenant.NewServiceWithRepository(tenant.NewGORMRepository(tx))
			t := &moduleTx{ctx: ctx, h: &bound, workspace: workspace, schema: firm.SchemaName, actor: actor, module: module}
			return job.Run(context.WithValue(ctx, moduleJobContextKey{}, t), host, moduleapi.JobRun{
				WorkspaceID: workspace, ActorID: actor, Today: time.Date(year, month, day, 0, 0, 0, 0, time.UTC),
			})
		})
		if err != nil && ctx.Err() == nil {
			log.Warn().Str("module", module).Str("job", job.Name).Str("firm_id", workspace).Msg("Scheduled module job failed for firm")
		}
	}
}

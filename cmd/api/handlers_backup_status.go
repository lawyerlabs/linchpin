package main

import (
	"net/http"

	"github.com/lawyerlabs/linchpin/internal/backupstatus"
)

type backupStatusReader interface {
	Read() backupstatus.Status
}

// GetBackupStatus reports the health of the self-hosted backups.
// @Summary Get backup status
// @Description Report the health of this installation's backups: the computed state (ok, stale, failing or not_configured), the last attempt and last full success, whether off-site backup is set up, and each repository's latest result and error code. Installations without a backup status file report not_configured. Error text, file paths and repository locations are never returned. Requires a current tenant owner or admin.
// @Tags Admin
// @Produce json
// @Security BearerAuth
// @Success 200 {object} backupstatus.Status
// @Failure 401 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Router /admin/backup-status [get]
func (h *Handlers) GetBackupStatus(w http.ResponseWriter, r *http.Request) {
	status := backupstatus.NotConfigured()
	if h.backupStatus != nil {
		status = h.backupStatus.Read()
	}
	w.Header().Set("Cache-Control", "no-store")
	respondJSON(w, http.StatusOK, status)
}

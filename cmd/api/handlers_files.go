package main

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/documents"
)

func (h *Handlers) fileActor(r *http.Request) documents.FileActor {
	route := h.tenantContextFromRequest(r)
	return documents.FileActor{Schema: route.schemaName, TenantID: route.tenantID, UserID: userIDFromRequest(r)}
}

func respondFileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, documents.ErrInvalidFile):
		respondError(w, http.StatusBadRequest, "Invalid file or destination")
	case errors.Is(err, documents.ErrFileForbidden):
		respondError(w, http.StatusForbidden, "Insufficient access to this file or destination")
	case errors.Is(err, documents.ErrFileNotFound):
		respondError(w, http.StatusNotFound, "File or destination not found")
	default:
		respondError(w, http.StatusInternalServerError, "Unable to complete the file request")
	}
}

// @Summary List files available to the current member
// @Tags Files
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param scope query string false "Destination type, paired with scope_id" Enums(matter,task)
// @Param scope_id query string false "Destination ID"
// @Success 200 {array} documents.WorkspaceFile
// @Router /tenants/{tenantID}/files [get]
func (h *Handlers) ListWorkspaceFiles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var scope *documents.FileScope
	if q.Has("scope") || q.Has("scope_id") {
		scope = &documents.FileScope{Type: q.Get("scope"), ID: q.Get("scope_id")}
	}
	files, err := h.workspaceFiles.List(r.Context(), h.fileActor(r), scope)
	if err != nil {
		respondFileError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	respondJSON(w, http.StatusOK, files)
}

// @Summary Upload one file to a matter or task
// @Tags Files
// @Accept mpfd
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param scope formData string true "Destination type" Enums(matter,task)
// @Param scope_id formData string true "Destination ID"
// @Param file formData file true "File, up to 10 MiB"
// @Success 201 {object} documents.WorkspaceFile
// @Router /tenants/{tenantID}/files [post]
func (h *Handlers) UploadWorkspaceFile(w http.ResponseWriter, r *http.Request) {
	const maxPayload = documents.MaxDocumentSizeBytes + 1<<20
	r.Body = http.MaxBytesReader(w, r.Body, maxPayload)
	// #nosec G120 -- MaxBytesReader bounds the entire multipart body.
	if err := r.ParseMultipartForm(maxPayload); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			respondError(w, http.StatusRequestEntityTooLarge, "File exceeds the 10 MiB limit")
			return
		}
		respondError(w, http.StatusBadRequest, "Invalid multipart file upload")
		return
	}
	form := r.MultipartForm
	defer func() { _ = form.RemoveAll() }()
	if len(form.File) != 1 || len(form.File["file"]) != 1 || len(form.Value["scope"]) != 1 || len(form.Value["scope_id"]) != 1 {
		respondError(w, http.StatusBadRequest, "Supply one file and one destination")
		return
	}
	header := form.File["file"][0]
	if header.Size > documents.MaxDocumentSizeBytes {
		respondError(w, http.StatusRequestEntityTooLarge, "File exceeds the 10 MiB limit")
		return
	}
	content, err := header.Open()
	if err != nil {
		respondFileError(w, err)
		return
	}
	defer func() { _ = content.Close() }()
	scope := documents.FileScope{Type: form.Value["scope"][0], ID: form.Value["scope_id"][0]}
	file, err := h.workspaceFiles.Upload(r.Context(), h.fileActor(r), scope, header.Filename, header.Header.Get("Content-Type"), header.Size, content)
	if err != nil {
		respondFileError(w, err)
		return
	}
	respondJSON(w, http.StatusCreated, file)
}

// @Summary Download a file through a currently accessible scope
// @Tags Files
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param fileID path string true "File ID"
// @Success 200 {file} file
// @Router /tenants/{tenantID}/files/{fileID}/download [get]
func (h *Handlers) DownloadWorkspaceFile(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "fileID")
	file, reader, err := h.workspaceFiles.Open(r.Context(), h.fileActor(r), id)
	if err != nil {
		respondFileError(w, err)
		return
	}
	defer func() { _ = reader.Close() }()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.FileName}))
	w.Header().Set("Content-Length", strconv.FormatInt(file.FileSize, 10))
	if _, err := io.Copy(w, reader); err != nil {
		panic(http.ErrAbortHandler)
	}
}

type fileShareRequest struct {
	Scope     string `json:"scope"`
	ScopeID   string `json:"scope_id"`
	Confirmed bool   `json:"confirmed"`
}

// @Summary Confirm sharing an existing file with a destination
// @Tags Files
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param fileID path string true "File ID"
// @Param request body fileShareRequest true "Destination and explicit confirmation"
// @Success 200 {object} documents.WorkspaceFile
// @Router /tenants/{tenantID}/files/{fileID}/shares [post]
func (h *Handlers) ShareWorkspaceFile(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "fileID")
	var req fileShareRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := taskBody(r, &req); err != nil || !req.Confirmed {
		respondError(w, http.StatusBadRequest, "Specify a destination and confirm sharing")
		return
	}
	file, err := h.workspaceFiles.Share(r.Context(), h.fileActor(r), id, documents.FileScope{Type: req.Scope, ID: req.ScopeID})
	if err != nil {
		respondFileError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, file)
}

// @Summary Remove a shared destination and retain the original file
// @Tags Files
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param fileID path string true "File ID"
// @Param scope path string true "Destination type" Enums(matter,task)
// @Param scopeID path string true "Destination ID"
// @Success 204 "Removed"
// @Router /tenants/{tenantID}/files/{fileID}/shares/{scope}/{scopeID} [delete]
func (h *Handlers) UnshareWorkspaceFile(w http.ResponseWriter, r *http.Request) {
	fileID := chi.URLParam(r, "fileID")
	dest := documents.FileScope{Type: chi.URLParam(r, "scope"), ID: chi.URLParam(r, "scopeID")}
	if err := h.workspaceFiles.Unshare(r.Context(), h.fileActor(r), fileID, dest); err != nil {
		respondFileError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

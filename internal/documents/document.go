package documents

import (
	"fmt"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/internal/models"
)

const (
	DocumentTypeSupportingDocument = "supporting_document"
	ReviewStatusPending            = "PENDING"
	LifecycleStatusActive          = "ACTIVE"
	MaxDocumentSizeBytes           = 10 << 20
)

// Document is one stored file row in a tenant's documents table.
type Document struct {
	ID              string    `json:"id"`
	TenantID        string    `json:"tenant_id"`
	EntityType      string    `json:"entity_type"`
	EntityID        string    `json:"entity_id"`
	DocumentType    string    `json:"document_type"`
	FileName        string    `json:"file_name"`
	ContentType     string    `json:"content_type"`
	FileSize        int64     `json:"file_size"`
	StorageKey      string    `json:"-"`
	ReviewStatus    string    `json:"review_status"`
	LifecycleStatus string    `json:"lifecycle_status"`
	UploadedBy      string    `json:"uploaded_by"`
	CreatedAt       time.Time `json:"created_at"`
}

func documentToModel(doc *Document) *models.Document {
	return &models.Document{
		ID:              doc.ID,
		TenantID:        doc.TenantID,
		EntityType:      doc.EntityType,
		EntityID:        doc.EntityID,
		DocumentType:    doc.DocumentType,
		FileName:        doc.FileName,
		ContentType:     doc.ContentType,
		FileSize:        doc.FileSize,
		StorageKey:      doc.StorageKey,
		ReviewStatus:    doc.ReviewStatus,
		LifecycleStatus: doc.LifecycleStatus,
		UploadedBy:      doc.UploadedBy,
		CreatedAt:       doc.CreatedAt.UTC(),
	}
}

func normalizeContentType(contentType, fileName string) string {
	if normalized := strings.TrimSpace(contentType); normalized != "" {
		return normalized
	}
	if guessed := mime.TypeByExtension(filepath.Ext(fileName)); guessed != "" {
		return guessed
	}
	return "application/octet-stream"
}

func buildStorageKey(tenantID string, createdAt time.Time, documentID, fileName string) string {
	ext := filepath.Ext(fileName)
	name := strings.TrimSuffix(fileName, ext)
	if name == "" {
		name = "document"
	}
	return filepath.Join(tenantID, createdAt.Format("2006"), createdAt.Format("01"), fmt.Sprintf("%s_%s%s", documentID, name, ext))
}

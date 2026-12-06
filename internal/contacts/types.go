package contacts

import (
	"errors"
	"time"

	"github.com/lib/pq"
)

// ErrContactNotFound is returned when a contact is not found
var ErrContactNotFound = errors.New("contact not found")

// ContactType represents the type of contact
type ContactType string

const (
	ContactTypeCustomer ContactType = "CUSTOMER"
	ContactTypeSupplier ContactType = "SUPPLIER"
	ContactTypeBoth     ContactType = "BOTH"
)

// Contact represents a customer or supplier
type Contact struct {
	ID           string         `json:"id"`
	TenantID     string         `json:"tenant_id"`
	Code         string         `json:"code,omitempty"`
	Name         string         `json:"name"`
	ContactType  ContactType    `json:"contact_type"`
	RegCode      string         `json:"reg_code,omitempty"`
	Email        string         `json:"email,omitempty"`
	Phone        string         `json:"phone,omitempty"`
	AddressLine1 string         `json:"address_line1,omitempty"`
	AddressLine2 string         `json:"address_line2,omitempty"`
	City         string         `json:"city,omitempty"`
	PostalCode   string         `json:"postal_code,omitempty"`
	CountryCode  string         `json:"country_code"`
	IsActive     bool           `json:"is_active"`
	Notes        string         `json:"notes,omitempty"`
	Tags         pq.StringArray `json:"tags" gorm:"type:text[];default:'{}'"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

// CreateContactRequest is the request to create a contact
type CreateContactRequest struct {
	ID           string      `json:"-"`
	Code         string      `json:"code,omitempty"`
	Name         string      `json:"name"`
	ContactType  ContactType `json:"contact_type"`
	RegCode      string      `json:"reg_code,omitempty"`
	Email        string      `json:"email,omitempty"`
	Phone        string      `json:"phone,omitempty"`
	AddressLine1 string      `json:"address_line1,omitempty"`
	AddressLine2 string      `json:"address_line2,omitempty"`
	City         string      `json:"city,omitempty"`
	PostalCode   string      `json:"postal_code,omitempty"`
	CountryCode  string      `json:"country_code,omitempty"`
	Notes        string      `json:"notes,omitempty"`
	Tags         []string    `json:"tags,omitempty"`
}

// UpdateContactRequest is the request to update a contact
type UpdateContactRequest struct {
	Name         *string   `json:"name,omitempty"`
	RegCode      *string   `json:"reg_code,omitempty"`
	Email        *string   `json:"email,omitempty"`
	Phone        *string   `json:"phone,omitempty"`
	AddressLine1 *string   `json:"address_line1,omitempty"`
	AddressLine2 *string   `json:"address_line2,omitempty"`
	City         *string   `json:"city,omitempty"`
	PostalCode   *string   `json:"postal_code,omitempty"`
	CountryCode  *string   `json:"country_code,omitempty"`
	Notes        *string   `json:"notes,omitempty"`
	Tags         *[]string `json:"tags,omitempty"`
	IsActive     *bool     `json:"is_active,omitempty"`
}

// ContactFilter provides filtering options for listing contacts
type ContactFilter struct {
	ContactType ContactType
	ActiveOnly  bool
	Search      string
}

// ImportContactsRequest contains CSV payload for bulk contact import.
type ImportContactsRequest struct {
	CSVContent string `json:"csv_content"`
	FileName   string `json:"file_name,omitempty"`
}

// ImportContactsResult summarizes a bulk contact import.
type ImportContactsResult struct {
	FileName        string                   `json:"file_name,omitempty"`
	RowsProcessed   int                      `json:"rows_processed"`
	ContactsCreated int                      `json:"contacts_created"`
	RowsSkipped     int                      `json:"rows_skipped"`
	Errors          []ImportContactsRowError `json:"errors,omitempty"`
}

// ImportContactsRowError describes a row-level import failure.
type ImportContactsRowError struct {
	Row     int    `json:"row"`
	Name    string `json:"name,omitempty"`
	Message string `json:"message"`
}

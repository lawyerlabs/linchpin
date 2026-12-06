package contacts

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestContactType_Values(t *testing.T) {
	tests := []struct {
		name     string
		ct       ContactType
		expected string
	}{
		{"customer", ContactTypeCustomer, "CUSTOMER"},
		{"supplier", ContactTypeSupplier, "SUPPLIER"},
		{"both", ContactTypeBoth, "BOTH"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, string(tt.ct))
		})
	}
}

func TestContact_Defaults(t *testing.T) {
	contact := Contact{
		ID:          "contact-123",
		TenantID:    "tenant-456",
		Name:        "Test Company",
		ContactType: ContactTypeCustomer,
		CountryCode: "EE",
		IsActive:    true,
	}

	assert.Equal(t, "contact-123", contact.ID)
	assert.Equal(t, "tenant-456", contact.TenantID)
	assert.Equal(t, "Test Company", contact.Name)
	assert.Equal(t, ContactTypeCustomer, contact.ContactType)
	assert.Equal(t, "EE", contact.CountryCode)
	assert.True(t, contact.IsActive)

}

func TestCreateContactRequest_Minimal(t *testing.T) {
	req := CreateContactRequest{
		Name:        "New Customer",
		ContactType: ContactTypeCustomer,
	}

	assert.Equal(t, "New Customer", req.Name)
	assert.Equal(t, ContactTypeCustomer, req.ContactType)
	assert.Equal(t, "", req.Email)

}

func TestCreateContactRequest_Full(t *testing.T) {
	req := CreateContactRequest{
		Code:        "CUST-001",
		Name:        "Full Customer",
		ContactType: ContactTypeBoth,
		RegCode:     "12345678",

		Email:        "test@example.com",
		Phone:        "+372 5551234",
		AddressLine1: "Main Street 1",
		AddressLine2: "Suite 100",
		City:         "Toronto",
		PostalCode:   "10111",
		CountryCode:  "EE",

		Notes: "Important customer",
	}

	assert.Equal(t, "CUST-001", req.Code)
	assert.Equal(t, "Full Customer", req.Name)
	assert.Equal(t, ContactTypeBoth, req.ContactType)

	assert.Equal(t, "test@example.com", req.Email)

}

func TestUpdateContactRequest_PartialUpdate(t *testing.T) {
	name := "Updated Name"
	email := "new@example.com"
	active := false

	req := UpdateContactRequest{
		Name:     &name,
		Email:    &email,
		IsActive: &active,
	}

	assert.Equal(t, "Updated Name", *req.Name)
	assert.Equal(t, "new@example.com", *req.Email)
	assert.False(t, *req.IsActive)
	assert.Nil(t, req.Phone)

}

func TestContactFilter_ActiveOnly(t *testing.T) {
	filter := ContactFilter{
		ActiveOnly: true,
	}

	assert.True(t, filter.ActiveOnly)
	assert.Equal(t, ContactType(""), filter.ContactType)
}

func TestContactFilter_ByType(t *testing.T) {
	filter := ContactFilter{
		ContactType: ContactTypeSupplier,
	}

	assert.Equal(t, ContactTypeSupplier, filter.ContactType)
}

func TestContactFilter_WithSearch(t *testing.T) {
	filter := ContactFilter{
		Search:     "acme",
		ActiveOnly: true,
	}

	assert.Equal(t, "acme", filter.Search)
	assert.True(t, filter.ActiveOnly)
}

func TestContact_SupplierType(t *testing.T) {
	contact := Contact{
		ID:          "supp-123",
		Name:        "Supplier Inc",
		ContactType: ContactTypeSupplier,

		CountryCode: "DE",
	}

	assert.Equal(t, ContactTypeSupplier, contact.ContactType)

	assert.Equal(t, "DE", contact.CountryCode)
}

func TestNewService(t *testing.T) {
	// Test that NewService creates a service with nil pool
	service := NewService(nil)
	assert.NotNil(t, service)
}

func TestNewService_WithNilPool(t *testing.T) {
	// Service can be created without a pool for testing
	service := NewService(nil)
	assert.NotNil(t, service, "NewService should return a non-nil service even with nil pool")
}

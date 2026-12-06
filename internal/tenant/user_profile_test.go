package tenant

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateUserProfile(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestUser(&User{ID: "u1", Email: "a@example.com", Name: "A", LicenseType: "none", IsActive: true})
	svc := NewServiceWithRepository(repo)
	ctx := context.Background()
	str := func(s string) *string { return &s }

	got, err := svc.UpdateUserProfile(ctx, "u1", &UpdateUserProfileRequest{
		Phone: str(" 416-555-0100 "), Jurisdiction: str("on"), LicenseType: str("lawyer"), LicenseNumber: str("12345a")})
	require.NoError(t, err)
	assert.Equal(t, "416-555-0100", got.Phone)
	assert.Equal(t, "ON", got.Jurisdiction)
	assert.Equal(t, "lawyer", got.LicenseType)
	assert.Equal(t, "12345A", got.LicenseNumber)
	assert.Equal(t, "A", got.Name, "omitted fields unchanged")

	got, err = svc.UpdateUserProfile(ctx, "u1", &UpdateUserProfileRequest{LicenseType: str("none")})
	require.NoError(t, err)
	assert.Empty(t, got.LicenseNumber, "none clears the number")
	assert.Equal(t, "ON", got.Jurisdiction)

	for name, req := range map[string]*UpdateUserProfileRequest{
		"blank name":         {Name: str("  ")},
		"bad license type":   {LicenseType: str("notary")},
		"bad jurisdiction":   {Jurisdiction: str("Ontario")},
		"bad number":         {LicenseType: str("lawyer"), LicenseNumber: str("12 34")},
		"number, no license": {LicenseNumber: str("12345A")},
		"number with none":   {LicenseType: str("none"), LicenseNumber: str("12345A")},
	} {
		_, err := svc.UpdateUserProfile(ctx, "u1", req)
		assert.ErrorIs(t, err, ErrUserProfile, name)
	}

	_, err = svc.UpdateUserProfile(ctx, "missing", &UpdateUserProfileRequest{Phone: str("1")})
	assert.ErrorIs(t, err, ErrUserNotFound)
}

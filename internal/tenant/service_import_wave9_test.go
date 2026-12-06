package tenant

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTenantWave9PasswordGuardBranches(t *testing.T) {
	repo := NewMockRepository()
	service := newTestServiceWithRepository(repo)
	user, err := service.CreateUser(context.Background(), &CreateUserRequest{
		Email:    "long-password@example.com",
		Password: "oldpassword123",
		Name:     "Long Password",
	})
	require.NoError(t, err)

	err = service.ChangeUserPassword(context.Background(), user.ID, "oldpassword123", strings.Repeat("x", 73))
	require.ErrorContains(t, err, "hash password")

	defaultCostService := NewServiceWithRepository(NewMockRepository())
	defaultCostService.passwordHashCost = 0
	hash, err := defaultCostService.hashPassword("new-password")
	require.NoError(t, err)
	assert.NotEmpty(t, hash)
}

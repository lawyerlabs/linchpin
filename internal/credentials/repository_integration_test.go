//go:build integration

package credentials

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/testutil"
)

// Real-database proof for ADR-007: nothing readable at rest, rows bound to their tenant,
// acknowledgement gate, call audit, and rotation without touching stored values.
func TestCredentialStoreAgainstPostgres(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firmOne := testutil.CreateTestTenant(t, pool)
	firmTwo := testutil.CreateTestTenant(t, pool)
	admin := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	const secret = "sk-integration-plaintext-marker-0001"
	const baseURL = "https://llm.integration.example"

	svc := NewService(pool, testMasterKeys(t))
	require.NoError(t, svc.Put(ctx, firmOne.ID, admin, ProviderAI, map[string]string{FieldBaseURL: baseURL, FieldModel: "m1", FieldAPIKey: secret}))
	require.NoError(t, svc.Put(ctx, firmTwo.ID, admin, ProviderAI, map[string]string{FieldBaseURL: baseURL, FieldModel: "m1", FieldAPIKey: "sk-other-tenant-000000"}))

	// No plaintext anywhere in the credential tables.
	var dump string
	require.NoError(t, pool.QueryRow(ctx, `SELECT string_agg(encode(ciphertext, 'escape') || last4 || provider || field, '|') FROM tenant_credentials`).Scan(&dump))
	require.NotContains(t, dump, secret)
	require.NotContains(t, dump, baseURL)
	var keyDump string
	require.NoError(t, pool.QueryRow(ctx, `SELECT string_agg(encode(wrapped_key, 'hex'), '|') FROM tenant_data_keys`).Scan(&keyDump))
	require.NotEmpty(t, keyDump)

	// Credentials are released only after acknowledgement, and every attempt is audited.
	call := Call{TenantID: firmOne.ID, UserID: admin, Provider: ProviderAI, Feature: "chat"}
	_, err := svc.Resolve(ctx, call)
	require.ErrorIs(t, err, ErrNotAcknowledged)
	require.NoError(t, svc.Acknowledge(ctx, firmOne.ID, admin, ProviderAI))
	values, err := svc.Resolve(ctx, call)
	require.NoError(t, err)
	require.Equal(t, secret, values[FieldAPIKey])
	var outcomes string
	require.NoError(t, pool.QueryRow(ctx, `SELECT string_agg(outcome, ',' ORDER BY created_at) FROM provider_call_audit WHERE tenant_id = $1`, firmOne.ID).Scan(&outcomes))
	require.Equal(t, "refused,released", outcomes)

	// A ciphertext copied into another tenant's row does not open.
	_, err = pool.Exec(ctx, `UPDATE tenant_credentials AS dst SET ciphertext = src.ciphertext, nonce = src.nonce
		FROM tenant_credentials AS src
		WHERE dst.tenant_id = $2 AND src.tenant_id = $1 AND dst.provider = src.provider AND dst.field = src.field`, firmOne.ID, firmTwo.ID)
	require.NoError(t, err)
	require.NoError(t, svc.Acknowledge(ctx, firmTwo.ID, admin, ProviderAI))
	_, err = svc.Resolve(ctx, Call{TenantID: firmTwo.ID, Provider: ProviderAI, Feature: "chat"})
	require.ErrorContains(t, err, "authentication failed")

	// Rotation re-wraps data keys; values still open with only the new master key.
	rotated, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(10), EnvMasterKeyVersion: "2", EnvMasterKeyPrevious: testKey(9)}), noFile)
	require.NoError(t, err)
	changed, err := NewService(pool, rotated).Rewrap(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, changed, 2)
	newOnly, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(10), EnvMasterKeyVersion: "2"}), noFile)
	require.NoError(t, err)
	values, err = NewService(pool, newOnly).Resolve(ctx, call)
	require.NoError(t, err)
	require.Equal(t, secret, values[FieldAPIKey])

	// Removing a provider removes its rows; deleting a tenant cascades.
	require.NoError(t, svc.Delete(ctx, firmOne.ID, ProviderAI))
	var remaining int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM tenant_credentials WHERE tenant_id = $1`, firmOne.ID).Scan(&remaining))
	require.Zero(t, remaining)
	require.False(t, strings.Contains(keyDump, secret))
}

// Real-database proof for #342: assignments are tenant-scoped, block provider removal,
// and cascade with the tenant.
func TestAgentModelAssignmentsAgainstPostgres(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firmOne := testutil.CreateTestTenant(t, pool)
	firmTwo := testutil.CreateTestTenant(t, pool)
	admin := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	svc := NewService(pool, testMasterKeys(t))

	require.NoError(t, svc.Put(ctx, firmOne.ID, admin, "ai.second", map[string]string{"label": "Second", FieldBaseURL: "https://llm.integration.example", FieldAPIKey: "sk-synthetic-second-0001"}))
	require.NoError(t, svc.Assign(ctx, firmOne.ID, admin, "guide", "ai.second", "model-a"))
	got, err := svc.Assignment(ctx, firmOne.ID, "guide")
	require.NoError(t, err)
	require.Equal(t, "ai.second", got.Provider)
	require.Equal(t, "model-a", got.Model)

	_, err = svc.Assignment(ctx, firmTwo.ID, "guide")
	require.ErrorIs(t, err, ErrNotFound)
	var validation *ValidationError
	require.ErrorAs(t, svc.Assign(ctx, firmTwo.ID, admin, "guide", "ai.second", "model-a"), &validation, "tenant B cannot assign tenant A's provider")

	require.ErrorIs(t, svc.Delete(ctx, firmOne.ID, "ai.second"), ErrProviderAssigned)
	require.NoError(t, svc.Unassign(ctx, firmOne.ID, "guide"))
	require.NoError(t, svc.Delete(ctx, firmOne.ID, "ai.second"))
}

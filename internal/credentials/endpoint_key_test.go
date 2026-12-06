package credentials

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChangingAIEndpointRequiresEnteringItsKey(t *testing.T) {
	ctx := t.Context()
	svc, _ := newTestService(t)
	configureAI(t, svc)
	call := Call{TenantID: "tenant-1", Provider: ProviderAI, Feature: "agent_run"}
	endpoint := "https://replacement.example"
	for _, fields := range []map[string]string{
		{FieldBaseURL: endpoint},
		{FieldBaseURL: endpoint, FieldAPIKey: "  "},
	} {
		var validation *ValidationError
		require.ErrorAs(t, svc.Put(ctx, call.TenantID, "admin-1", ProviderAI, fields), &validation)
		values, err := svc.Resolve(ctx, call)
		require.NoError(t, err)
		require.Equal(t, "https://llm.example", values[FieldBaseURL])
		require.Equal(t, longSecret, values[FieldAPIKey])
	}

	const replacement = "synthetic-provider-secret"
	require.NoError(t, svc.Put(ctx, call.TenantID, "admin-1", ProviderAI, map[string]string{
		FieldBaseURL: endpoint, FieldAPIKey: replacement,
	}))
	values, err := svc.Resolve(ctx, call)
	require.NoError(t, err)
	require.Equal(t, endpoint, values[FieldBaseURL])
	require.Equal(t, replacement, values[FieldAPIKey])
}

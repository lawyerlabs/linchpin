package models

import "testing"

func TestCredentialTableNames(t *testing.T) {
	for want, got := range map[string]string{
		"tenant_data_keys":                 TenantDataKey{}.TableName(),
		"tenant_credentials":               TenantCredential{}.TableName(),
		"tenant_provider_acknowledgements": TenantProviderAcknowledgement{}.TableName(),
		"provider_call_audit":              ProviderCallAudit{}.TableName(),
	} {
		if got != want {
			t.Errorf("expected %s, got %s", want, got)
		}
	}
}

package main

import (
	"net/http"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/email"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWave7MainHelperEdges(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "/unit", nil)
	require.NoError(t, err)
	assert.Empty(t, userIDFromRequest(req))
}

func TestWave7EnvironmentHelperBranches(t *testing.T) {
	for _, key := range []string{"APP_ENV", "ENV", "GO_ENV"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv("APP_ENV", "")
			t.Setenv("ENV", "")
			t.Setenv("GO_ENV", "")
			t.Setenv("RAILWAY_ENVIRONMENT", "")
			t.Setenv(key, " production ")
			assert.True(t, isProductionEnvironment())
		})
	}

	t.Setenv("APP_ENV", "")
	t.Setenv("ENV", "")
	t.Setenv("GO_ENV", "")
	t.Setenv("RAILWAY_ENVIRONMENT", "production")
	assert.True(t, isProductionEnvironment())

	t.Setenv("PASSWORD_RESET_SMTP_HOST", "smtp.example.com")
	t.Setenv("PASSWORD_RESET_SMTP_FROM_EMAIL", "no-reply@example.com")
	t.Setenv("PASSWORD_RESET_SMTP_PORT", "bad")
	cfg := email.LoadPasswordResetSMTPConfig()
	require.NotNil(t, cfg)
	assert.Equal(t, 587, cfg.Port)
}

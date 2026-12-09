//go:build !ee

package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCoreCLIExcludesFinance(t *testing.T) {
	app, out, _ := newTestCLIApp()
	require.NoError(t, app.run(context.Background(), []string{"help"}))
	for _, command := range []string{"taxcodes", "tax-codes", "tax", "ledger", "banking"} {
		require.NotContains(t, out.String(), "  "+command+" ")
		require.ErrorContains(t, app.run(context.Background(), []string{command}), "unknown command")
	}
}

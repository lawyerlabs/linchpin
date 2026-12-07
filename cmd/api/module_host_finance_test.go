//go:build ee

package main

import (
	"testing"

	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// The assistant must not gain ledger transactions, and finance must be the only module that does.
func TestFinanceCapabilityIsFinanceOnly(t *testing.T) {
	assistant := newModuleHost(&Handlers{}, "assistant")
	_, ok := assistant.(finance.Services)
	require.False(t, ok, "assistant host must not satisfy finance.Services")

	fin := newModuleHost(&Handlers{}, finance.ID)
	_, ok = fin.(finance.Services)
	require.True(t, ok, "finance host must satisfy finance.Services")

	var _ moduleapi.Services = fin
}

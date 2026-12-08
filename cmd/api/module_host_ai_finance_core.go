//go:build !ee

package main

import (
	"context"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

func (moduleHostAI) CheckFinanceAssistant(context.Context, bool) error {
	return moduleapi.ErrNotFound
}

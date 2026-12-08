//go:build !ee

package main

import (
	"context"
	"fmt"
)

const cliFinanceEdition = false

func (a *cliApp) runEditionCommand(_ context.Context, command string, _ []string) error {
	return fmt.Errorf("unknown command %q", command)
}

func (a *cliApp) printEditionUsage() { return }

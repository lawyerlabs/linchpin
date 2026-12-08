//go:build ee

package main

import (
	"context"
	"fmt"
	"slices"
)

const cliFinanceEdition = true

type editionCLICommand struct {
	names []string
	run   func(*cliApp, context.Context, []string) error
	help  []string
}

var editionCLICommands []editionCLICommand

func (a *cliApp) runEditionCommand(ctx context.Context, command string, args []string) error {
	for _, entry := range editionCLICommands {
		if slices.Contains(entry.names, command) {
			return entry.run(a, ctx, args)
		}
	}
	return fmt.Errorf("unknown command %q", command)
}

func (a *cliApp) printEditionUsage() {
	for _, entry := range editionCLICommands {
		for _, line := range entry.help {
			_, _ = fmt.Fprintln(a.stdout, line)
		}
	}
}

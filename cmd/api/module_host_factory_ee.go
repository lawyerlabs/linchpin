//go:build ee

package main

import (
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// newModuleHost gives the finance module its ledger transactions and the calendar module its
// deadline writes. Every other module gets the plain host.
func newModuleHost(h *Handlers, id string) moduleapi.Services {
	if id == finance.ID {
		return financeHost{moduleHost{h, id}}
	}
	if id == calendarModuleID {
		return calendarHost{moduleHost{h, id}}
	}
	return moduleHost{h, id}
}

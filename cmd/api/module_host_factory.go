//go:build !ee

package main

import "github.com/lawyerlabs/linchpin/pkg/moduleapi"

// newModuleHost returns the plain host, or the calendar host for the calendar module.
// Core builds have no finance module, so no ledger transactions exist.
func newModuleHost(h *Handlers, id string) moduleapi.Services {
	if id == calendarModuleID {
		return calendarHost{moduleHost{h, id}}
	}
	return moduleHost{h, id}
}

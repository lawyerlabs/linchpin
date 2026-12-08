//go:build !ee

package main

import "github.com/lawyerlabs/linchpin/pkg/moduleapi"

// newModuleHost returns the plain host. Core builds have no finance module, so no ledger transactions exist.
func newModuleHost(h *Handlers, id string) moduleapi.Services {
	return moduleHost{h, id}
}

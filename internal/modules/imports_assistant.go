//go:build assistant && !ee

// Hand-written, not generated: official release builds register only the assistant; ee builds use
// imports_licensed_generated.go, which also registers finance.
package modules

import module1 "github.com/lawyerlabs/linchpin/ee/assistant"

func init() {
	module1.Register(Installed)
}

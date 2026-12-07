package main

import (
	"testing"
	"testing/fstest"

	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// TestUnlockAvailableRequiresEEModule verifies the Phase 4 invariant:
// unlockAvailable returns true only when the assistant module is in Installed,
// which only happens on an ee build (via the generated imports file).
func TestUnlockAvailableRequiresEEModule(t *testing.T) {
	h := &Handlers{}

	// No module, no unlock/licensing → false regardless.
	if modules.Installed[modules.PerpetualModule].ID != "" {
		t.Skip("assistant already registered; test expects a clean registry")
	}
	if h.unlockAvailable() {
		t.Fatal("unlockAvailable() true with nothing configured")
	}

	// Register a stub module + set env conditions for self-hosted.
	t.Setenv("SIGNUP_FIRST_USER_ONLY", "true")
	stub := moduleapi.Module{
		ID:         modules.PerpetualModule,
		Version:    "test",
		Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}},
	}
	modules.Installed.Register(stub)
	t.Cleanup(func() { delete(modules.Installed, modules.PerpetualModule) })

	// Still false: unlock and licensing are both nil.
	if h.unlockAvailable() {
		t.Fatal("unlockAvailable() true without unlock client")
	}

	// Wire a non-nil unlock and licensing (zero values satisfy the nil checks).
	h.unlock = &modules.Unlock{}
	h.licensing = &modules.Licensing{}

	if !h.unlockAvailable() {
		t.Fatal("unlockAvailable() false with module installed, self-hosted, unlock+licensing set")
	}

	// Confirm demoPublic() short-circuits it.
	t.Setenv("DEMO_MODE", "true")
	t.Setenv("DEMO_PUBLIC", "true")
	if h.unlockAvailable() {
		t.Fatal("unlockAvailable() true on public demo")
	}
}

// TestUnlockAvailableOnEEBuild runs only under -tags ee and confirms the module
// registered via init() makes unlockAvailable() return true on a self-hosted setup.
func TestUnlockAvailableOnEEBuild(t *testing.T) {
	if modules.Installed[modules.PerpetualModule].ID == "" {
		t.Skip("not an ee build")
	}
	t.Setenv("SIGNUP_FIRST_USER_ONLY", "true")
	h := &Handlers{
		unlock:    &modules.Unlock{},
		licensing: &modules.Licensing{},
	}
	if !h.unlockAvailable() {
		t.Fatal("unlockAvailable() false on ee build with self-hosted config")
	}
}

//go:build assistant && !ee

package modules

import "testing"

// Release builds ship the assistant (locked until unlocked) and never finance.
func TestAssistantBuildRegistersOnlyAssistant(t *testing.T) {
	if _, ok := Installed["assistant"]; !ok {
		t.Fatal("assistant not in Installed")
	}
	if _, ok := Installed["finance"]; ok {
		t.Fatal("finance must not be in assistant-only builds")
	}
}

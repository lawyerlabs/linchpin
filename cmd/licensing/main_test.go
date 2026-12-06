package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnsignedBillingEventRejectedBeforeDatabaseAccess(t *testing.T) {
	a := authority{billing: []byte("test-secret")}
	w := httptest.NewRecorder()
	a.billingEvent(w, httptest.NewRequest("POST", "/v1/events", strings.NewReader("{}")))
	if w.Code != 401 {
		t.Fatalf("unsigned event: got %d", w.Code)
	}
}

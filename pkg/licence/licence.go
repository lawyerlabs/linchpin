// Package licence is the signed module receipt shared by Linchpin installs and the licensing authority.
// The authority signs a Grant with its Ed25519 key; an install verifies it against the scope it asked for.
// Changing the encoding or validation here changes the wire format both sides depend on.
package licence

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Scope names one module for one workspace on one installation.
type Scope struct {
	Installation string `json:"installation"`
	Workspace    string `json:"workspace"`
	Module       string `json:"module"`
}

var moduleIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// ValidModuleID reports whether id is a lowercase module or job name: a letter, then up to 63 letters, digits or dashes.
func ValidModuleID(id string) bool { return moduleIDPattern.MatchString(id) }

func (s Scope) Valid() bool {
	return uuid.Validate(s.Installation) == nil && uuid.Validate(s.Workspace) == nil && moduleIDPattern.MatchString(s.Module)
}

// Grant is a signed entitlement receipt. Expires must be after Issued, except for a Perpetual grant:
// Perpetual with Expires 0 marks a never-expiring email unlock and is valid only for the assistant module.
type Grant struct {
	Scope
	Active    bool  `json:"active"`
	Revision  int64 `json:"revision"`
	Issued    int64 `json:"issued"`
	Expires   int64 `json:"expires"`
	Perpetual bool  `json:"perpetual,omitempty"`
}

// Current reports whether the grant allows writes at now. A perpetual grant never lapses.
func (g Grant) Current(now int64) bool { return g.Active && (g.Perpetual || g.Expires > now) }

// PerpetualModule is the only module whose receipts may never expire.
const PerpetualModule = "assistant"

// Sign encodes g as base64url(JSON) "." base64url(signature).
func Sign(key ed25519.PrivateKey, g Grant) (string, error) {
	data, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	return enc.EncodeToString(data) + "." + enc.EncodeToString(ed25519.Sign(key, data)), nil
}

// Verify checks the signature and that the grant matches scope with a valid period.
func Verify(key ed25519.PublicKey, receipt string, scope Scope) (Grant, error) {
	var g Grant
	body, sig, ok := strings.Cut(receipt, ".")
	enc := base64.RawURLEncoding
	data, e := enc.DecodeString(body)
	signature, se := enc.DecodeString(sig)
	if !ok || e != nil || se != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, data, signature) {
		return g, errors.New("invalid license signature")
	}
	if err := json.Unmarshal(data, &g); err != nil {
		return g, err
	}
	period := g.Expires > g.Issued && !g.Perpetual || g.Perpetual && g.Expires == 0 && scope.Module == PerpetualModule
	if !scope.Valid() || g.Scope != scope || g.Revision < 1 || g.Issued <= 0 || !period || g.Issued > time.Now().Add(time.Minute).Unix() {
		return g, errors.New("invalid license scope or validity period")
	}
	return g, nil
}

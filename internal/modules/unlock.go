package modules

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// ErrUnlockInput is a malformed email or code the authority refuses before checking it.
var ErrUnlockInput = errors.New("unlock input invalid")

// ErrUnlockRejected is a wrong, expired, used or locked code.
var ErrUnlockRejected = errors.New("unlock code rejected")

// ErrUnlockSendFailed is an email the authority could not send.
var ErrUnlockSendFailed = errors.New("unlock email not sent")

// ErrUnlockNotConfigured is an authority with no mail server configured.
var ErrUnlockNotConfigured = errors.New("unlock email not configured")

// ErrUnlockRateLimited is the authority's per-address or global limit on code requests.
var ErrUnlockRateLimited = errors.New("too many unlock requests")

// ErrUnlockReceipt is an authority receipt that does not verify for this installation, workspace and module.
var ErrUnlockReceipt = errors.New("unlock receipt invalid")

// ErrUnlockUnavailable is an authority that is unreachable or failing internally.
var ErrUnlockUnavailable = errors.New("unlock service unavailable")

// Unlock proxies the authority's email unlock. It needs no installation credential: the endpoints are public
// and bound to the installation ID in the request.
type Unlock struct {
	installation, base string
	key                ed25519.PublicKey
	client             *http.Client
}

// NewUnlockFromEnv builds the client from the same settings as Licensing. It returns nil when they are unset
// or invalid, so the unlock routes stay unavailable rather than failing at startup.
func NewUnlockFromEnv() *Unlock {
	installation := os.Getenv("LINCHPIN_INSTALLATION_ID")
	u, err := url.Parse(os.Getenv("LINCHPIN_LICENSING_URL"))
	key, ke := base64.StdEncoding.DecodeString(os.Getenv("LINCHPIN_LICENSING_PUBLIC_KEY"))
	if uuid.Validate(installation) != nil || err != nil || ke != nil || len(key) != ed25519.PublicKeySize || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil
	}
	return &Unlock{installation: installation, base: strings.TrimRight(u.String(), "/"), key: key, client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Installation is the installation ID this client unlocks; core takes the workspace ID from its own session.
func (u *Unlock) Installation() string { return u.installation }

// Start asks the authority to email a code. The caller passes the workspace it has already authorized.
func (u *Unlock) Start(ctx context.Context, workspace, email string) error {
	_, err := u.post(ctx, "/v1/unlock/start", workspace, email, "")
	return err
}

// Confirm exchanges the emailed code for a signed receipt and verifies it locally before returning it.
func (u *Unlock) Confirm(ctx context.Context, workspace, email, code string) (string, Grant, error) {
	receipt, err := u.post(ctx, "/v1/unlock/confirm", workspace, email, code)
	if err != nil {
		return "", Grant{}, err
	}
	g, err := Verify(u.key, receipt, Scope{u.installation, workspace, PerpetualModule})
	if err != nil {
		// A receipt the authority signed but we cannot verify is an authority fault, not user input.
		return "", Grant{}, ErrUnlockReceipt
	}
	return receipt, g, nil
}

func (u *Unlock) post(ctx context.Context, path, workspace, email, code string) (string, error) {
	body := map[string]string{"installation": u.installation, "workspace": workspace, "email": email}
	if code != "" {
		body["code"] = code
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.base+path, bytes.NewReader(data))
	if err != nil {
		return "", ErrUnlockUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := u.client.Do(req)
	if err != nil {
		// The error can echo the URL and body, so it is not returned or logged.
		return "", ErrUnlockUnavailable
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK, http.StatusAccepted:
	case http.StatusBadRequest:
		return "", ErrUnlockInput
	case http.StatusForbidden:
		return "", ErrUnlockRejected
	case http.StatusTooManyRequests:
		return "", ErrUnlockRateLimited
	case http.StatusBadGateway:
		return "", ErrUnlockSendFailed
	case http.StatusServiceUnavailable:
		return "", ErrUnlockNotConfigured
	default:
		return "", ErrUnlockUnavailable
	}
	// A receipt is a few hundred bytes; the start answer is a short JSON object.
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || len(raw) > 8192 {
		return "", ErrUnlockUnavailable
	}
	return strings.TrimSpace(string(raw)), nil
}

// EnableUnlock turns the assistant on from a stored receipt with no network call, so an unlocked install keeps
// working while the authority is offline. It verifies the receipt the caller just obtained before saving it.
func (l *Licensing) EnableUnlock(ctx context.Context, workspace, id, actor, receipt string) error {
	if _, ok := Installed[id]; !ok {
		return ErrUnknownModule
	}
	if l == nil {
		return errors.New("installation is not license-managed")
	}
	g, err := Verify(l.key, receipt, l.scope(workspace, id))
	if err != nil {
		return ErrUnlockReceipt
	}
	if !g.Perpetual || !g.Current(time.Now().Unix()) {
		return ErrNoEntitlement
	}
	// The receipt is saved in the same transaction as the enable, so a non-admin cannot store one.
	return database.SetModuleEnabledWithReceipt(ctx, l.pool, workspace, id, actor, receipt, g.Revision, g.Issued, func(stored string) error {
		g, err := Verify(l.key, stored, l.scope(workspace, id))
		if err != nil {
			return err
		}
		if !g.Current(time.Now().Unix()) {
			return ErrNoEntitlement
		}
		return nil
	})
}

// NewUnlockForTest points an Unlock at an arbitrary base URL, for integration tests.
func NewUnlockForTest(installation, base string, key ed25519.PublicKey, client *http.Client) *Unlock {
	return &Unlock{installation: installation, base: strings.TrimRight(base, "/"), key: key, client: client}
}

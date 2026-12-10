package modules

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/pkg/license"
)

// The receipt format lives in pkg/license so the licensing authority can share it.
type (
	Scope = license.Scope
	Grant = license.Grant
)

// PerpetualModule is the only module whose receipts may never expire.
const PerpetualModule = license.PerpetualModule

var (
	Sign   = license.Sign
	Verify = license.Verify
)

var ErrModuleAdminRequired = database.ErrModuleAdminRequired
var ErrNoEntitlement = errors.New("no current entitlement")
var ErrUnknownModule = errors.New("module is not installed")

type Access struct {
	Enabled bool `json:"enabled"`
	Read    bool `json:"read"`
	Write   bool `json:"write"`
}
type Licensing struct {
	pool                      *pgxpool.Pool
	installation, base, token string
	key                       ed25519.PublicKey
	client                    *http.Client
}

// The official authority. Official builds always use it; other builds use it unless both settings override it.
// Rotating its signing key needs a release that updates DefaultLicensingPublicKey.
const (
	DefaultLicensingURL       = "https://licensing.lawyerxlabs.com"
	DefaultLicensingPublicKey = "FcmQuM4aB7Bdsrn4fJUDeKsZWw2TS/GYDdICgvISMeY="
)

// ErrNoCredential is a renewal the authority would refuse: /v1/check needs an installation credential.
// OpenLicensing always loads one, so only a Licensing built by hand can lack it.
var ErrNoCredential = errors.New("this module needs an installation credential")

// OpenLicensing resolves the authority, key, credential and installation ID, and binds the ID in the database.
// Licensing is always on: an install with no settings uses the official authority, a generated ID and a
// generated credential stored beside the ID. LINCHPIN_INSTALLATION_TOKEN, when set, wins over the stored one.
func OpenLicensing(ctx context.Context, pool *pgxpool.Pool) (*Licensing, error) {
	base, encoded, err := licensingAuthority()
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(base)
	key, ke := base64.StdEncoding.DecodeString(encoded)
	token := os.Getenv("LINCHPIN_INSTALLATION_TOKEN")
	installation := os.Getenv("LINCHPIN_INSTALLATION_ID")
	if installation != "" && uuid.Validate(installation) != nil || err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || ke != nil || len(key) != ed25519.PublicKeySize || token != "" && len(token) < 32 {
		return nil, errors.New("invalid licensing URL, installation ID, key or installation credential")
	}
	bound, err := database.BoundInstallation(ctx, pool)
	if err != nil {
		return nil, err
	}
	switch {
	case installation == "" && bound != "":
		installation = bound
	case installation == "":
		installation = uuid.NewString()
	case bound != "" && bound != installation:
		return nil, errors.New("installation ID must match the existing managed installation")
	}
	if err := database.BindInstallation(ctx, pool, installation, Installed); err != nil {
		return nil, err
	}
	if token == "" {
		if token, err = database.InstallationToken(ctx, pool, newInstallationToken()); err != nil {
			return nil, err
		}
	}
	return &Licensing{pool: pool, installation: installation, base: strings.TrimRight(u.String(), "/"), key: key, token: token, client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// newInstallationToken is 32 random bytes, base64url without padding (43 characters).
func newInstallationToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// licensingAuthority returns the authority URL and base64 public key from the environment or the official defaults.
func licensingAuthority() (base, encoded string, err error) {
	base, encoded = os.Getenv("LINCHPIN_LICENSING_URL"), os.Getenv("LINCHPIN_LICENSING_PUBLIC_KEY")
	// Disabling this check does not license ee code; see ee/LICENSE section 7.
	if OfficialBuild && (base != "" || encoded != "") {
		return "", "", errors.New("official Linchpin builds use only the official licensing service; unset LINCHPIN_LICENSING_URL and LINCHPIN_LICENSING_PUBLIC_KEY")
	}
	if (base == "") != (encoded == "") {
		// A URL with the official key, or a key with the official URL, would reject every receipt.
		return "", "", errors.New("set both LINCHPIN_LICENSING_URL and LINCHPIN_LICENSING_PUBLIC_KEY, or neither to use the official authority")
	}
	if base == "" {
		return DefaultLicensingURL, DefaultLicensingPublicKey, nil
	}
	return base, encoded, nil
}

func (l *Licensing) scope(workspace, id string) Scope {
	return Scope{Installation: l.installation, Workspace: workspace, Module: id}
}
func (l *Licensing) Access(ctx context.Context, workspace, id string) (Access, error) {
	if _, ok := Installed[id]; !ok {
		return Access{}, nil
	}
	if l == nil {
		return Access{true, true, true}, nil
	}
	enabled, receipt, err := database.ModuleReceipt(ctx, l.pool, workspace, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Access{}, nil
	}
	if err != nil {
		return Access{}, err
	}
	return l.ReceiptAccess(workspace, id, enabled, receipt)
}

// ReceiptAccess also lets the transaction host check a row locked on its own connection.
func (l *Licensing) ReceiptAccess(workspace, id string, enabled bool, receipt string) (Access, error) {
	if !enabled {
		return Access{}, nil
	}
	g, err := Verify(l.key, receipt, l.scope(workspace, id))
	if err != nil {
		return Access{}, err
	}
	return Access{true, true, g.Current(time.Now().Unix())}, nil
}

func (l *Licensing) Refresh(ctx context.Context, workspace, id string) error {
	if l.token == "" {
		return ErrNoCredential
	}
	scope := l.scope(workspace, id)
	data, err := json.Marshal(scope)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.base+"/v1/check", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+l.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := l.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusForbidden {
		return ErrNoEntitlement
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("licensing authority returned %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || len(raw) > 8192 {
		return errors.New("invalid license response")
	}
	receipt := strings.TrimSpace(string(raw))
	g, err := Verify(l.key, receipt, scope)
	if err != nil {
		return err
	}
	if !g.Perpetual && g.Expires <= time.Now().Unix() {
		return errors.New("expired licensing response")
	}
	return database.SaveModuleReceipt(ctx, l.pool, workspace, id, g.Revision, g.Issued, receipt)
}

func (l *Licensing) Enable(ctx context.Context, workspace, id, actor string, on bool) error {
	if _, ok := Installed[id]; !ok {
		return ErrUnknownModule
	}
	if l == nil {
		return errors.New("installation is not license-managed")
	}
	if !on {
		return database.SetModuleEnabled(ctx, l.pool, workspace, id, actor, false, nil)
	}
	if err := l.Refresh(ctx, workspace, id); err != nil {
		return err
	}
	return database.SetModuleEnabled(ctx, l.pool, workspace, id, actor, true, func(receipt string) error {
		g, err := Verify(l.key, receipt, l.scope(workspace, id))
		if err != nil {
			return err
		}
		if !g.Current(time.Now().Unix()) {
			return ErrNoEntitlement
		}
		return nil
	})
}

func (l *Licensing) RefreshEnabled(ctx context.Context) error {
	if l.token == "" {
		// Without a credential only perpetual receipts exist to keep, and they need no renewal.
		return nil
	}
	scopes, err := database.EnabledModules(ctx, l.pool)
	if err != nil {
		return err
	}
	var first error
	for _, s := range scopes {
		if l.perpetual(ctx, s.Workspace, s.Module) {
			continue
		}
		if err := l.Refresh(ctx, s.Workspace, s.Module); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// perpetual reports whether the stored receipt never expires, so the heartbeat has nothing to renew.
func (l *Licensing) perpetual(ctx context.Context, workspace, id string) bool {
	_, receipt, err := database.ModuleReceipt(ctx, l.pool, workspace, id)
	if err != nil {
		return false
	}
	g, err := Verify(l.key, receipt, l.scope(workspace, id))
	return err == nil && g.Perpetual
}

type accessKey struct{}

func WithAccess(ctx context.Context, a Access) context.Context {
	return context.WithValue(ctx, accessKey{}, a)
}

func RequestAccess(ctx context.Context) Access {
	if a, ok := ctx.Value(accessKey{}).(Access); ok {
		return a
	}
	return Access{true, true, true}
}

// NewLicensingForTest builds a Licensing without binding the shared installation row, for integration tests.
func NewLicensingForTest(pool *pgxpool.Pool, installation string, key ed25519.PublicKey, client *http.Client) *Licensing {
	return &Licensing{pool: pool, installation: installation, key: key, client: client}
}

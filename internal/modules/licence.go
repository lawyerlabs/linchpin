package modules

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
)

type Scope struct {
	Installation string `json:"installation"`
	Workspace    string `json:"workspace"`
	Module       string `json:"module"`
}

var moduleIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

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

func Sign(key ed25519.PrivateKey, g Grant) (string, error) {
	data, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	return enc.EncodeToString(data) + "." + enc.EncodeToString(ed25519.Sign(key, data)), nil
}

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

// ErrNoCredential is a renewal the authority would refuse: /v1/check needs LINCHPIN_INSTALLATION_TOKEN.
var ErrNoCredential = errors.New("this module needs an installation credential")

// OpenLicensing resolves the authority, key, credential and installation ID, and binds the ID in the database.
// Licensing is always on: an install with no settings uses the official authority and a generated ID.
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
	return &Licensing{pool: pool, installation: installation, base: strings.TrimRight(u.String(), "/"), key: key, token: token, client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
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

func (l *Licensing) scope(workspace, id string) Scope { return Scope{l.installation, workspace, id} }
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

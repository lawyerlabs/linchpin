package modules

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrActivationInput is a code that is not 20 Crockford base32 characters, or a request the authority calls malformed.
var ErrActivationInput = errors.New("activation code malformed")

// ErrActivationRejected is a code the authority will not accept: unknown, canceled, used elsewhere or for
// another module. The authority gives one answer for all of them.
var ErrActivationRejected = errors.New("activation code not valid")

// ErrActivationConflict is a workspace whose grant is bound to a different installation credential.
var ErrActivationConflict = errors.New("workspace is activated on another installation")

// ErrActivationRateLimited is the authority's limit on activation attempts.
var ErrActivationRateLimited = errors.New("too many activation attempts")

// ErrActivationUnavailable is an authority that is unreachable, failing or answering outside the contract.
var ErrActivationUnavailable = errors.New("activation service unavailable")

// ErrActivationNotSupported is the perpetual module, which is unlocked by email rather than a paid code.
var ErrActivationNotSupported = errors.New("module is not activated with a code")

// crockford is the Crockford base32 alphabet: digits and upper-case letters without I, L, O and U.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// ValidActivationCode reports whether code, ignoring case, spaces and dashes, is 20 Crockford base32 characters.
func ValidActivationCode(code string) bool {
	n := 0
	for _, r := range code {
		switch {
		case r == ' ' || r == '-':
			continue
		case r >= 'a' && r <= 'z':
			r -= 'a' - 'A'
		case r > 'Z':
			return false
		}
		if !strings.ContainsRune(crockford, r) {
			return false
		}
		n++
	}
	return n == 20
}

// Activate redeems a paid activation code for this installation and workspace, then enables the module, which
// fetches the receipt the authority now issues on /v1/check. The code is sent as typed and never logged or
// returned; the authority binds the grant to the hash of this installation's credential.
func (l *Licensing) Activate(ctx context.Context, workspace, id, actor, code string) error {
	if id == PerpetualModule {
		return ErrActivationNotSupported
	}
	if _, ok := Installed[id]; !ok {
		return ErrUnknownModule
	}
	if l == nil {
		return errors.New("installation is not license-managed")
	}
	if !ValidActivationCode(code) {
		return ErrActivationInput
	}
	if l.token == "" {
		return ErrNoCredential
	}
	sum := sha256.Sum256([]byte(l.token))
	data, err := json.Marshal(map[string]string{
		"installation":              l.installation,
		"workspace":                 workspace,
		"module":                    id,
		"code":                      code,
		"installation_token_sha256": hex.EncodeToString(sum[:]),
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.base+"/v1/activate", bytes.NewReader(data))
	if err != nil {
		return ErrActivationUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := l.client.Do(req)
	if err != nil {
		// The error can echo the URL and body, so it is not returned or logged.
		return ErrActivationUnavailable
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	_ = res.Body.Close()
	switch res.StatusCode {
	case http.StatusNoContent:
	case http.StatusBadRequest:
		return ErrActivationInput
	case http.StatusForbidden:
		return ErrActivationRejected
	case http.StatusConflict:
		return ErrActivationConflict
	case http.StatusTooManyRequests:
		return ErrActivationRateLimited
	default:
		return ErrActivationUnavailable
	}
	return l.Enable(ctx, workspace, id, actor, true)
}

// NewLicensingWithAuthorityForTest builds a Licensing that talks to base with token, without binding the shared
// installation row, for integration tests.
func NewLicensingWithAuthorityForTest(pool *pgxpool.Pool, installation, base, token string, key ed25519.PublicKey, client *http.Client) *Licensing {
	return &Licensing{pool: pool, installation: installation, base: strings.TrimRight(base, "/"), token: token, key: key, client: client}
}

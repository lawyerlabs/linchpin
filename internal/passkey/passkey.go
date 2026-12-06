// Package passkey implements optional WebAuthn passkey enrollment and passwordless login.
//
// Ceremony state lives in PostgreSQL so begin and finish can land on different API instances.
// Each ceremony is bound to its purpose, to a secret held only by the initiating browser, and
// (for enrollment) to the verified user, and is consumed exactly once.
package passkey

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
)

const (
	// PurposeRegistration marks an enrollment ceremony.
	PurposeRegistration = "registration"
	// PurposeLogin marks a passwordless login ceremony.
	PurposeLogin = "login"

	// MaxPasskeysPerUser bounds how many passkeys one person can enroll.
	MaxPasskeysPerUser = 20
	// MaxOutstandingLogins bounds unconsumed anonymous login ceremonies across the installation.
	MaxOutstandingLogins = 10000
	// MaxLabelLength matches passkey_credentials.label.
	MaxLabelLength = 100

	defaultTimeout = 5 * time.Minute
)

var (
	// ErrVerification covers every client-caused failure: bad, expired, replayed or foreign ceremony,
	// wrong origin or RP, missing user verification, unknown or revoked credential. Callers must not
	// reveal which one occurred.
	ErrVerification = errors.New("passkey verification failed")
	// ErrNotFound is returned when a passkey does not exist for the user.
	ErrNotFound = errors.New("passkey not found")
	// ErrLimit is returned when the user already has the maximum number of passkeys.
	ErrLimit = errors.New("passkey limit reached")
	// ErrDuplicate is returned when the authenticator's credential is already enrolled.
	ErrDuplicate = errors.New("passkey already registered")
	// ErrBusy is returned when too many login ceremonies are outstanding.
	ErrBusy = errors.New("too many pending passkey sign-ins")
	// ErrInvalidLabel is returned for an over-long label.
	ErrInvalidLabel = errors.New("passkey name must be 100 characters or fewer")
)

// Config is the relying-party configuration. Passkeys are disabled when RPID is empty.
type Config struct {
	RPID          string
	RPDisplayName string
	Origins       []string
	Timeout       time.Duration
}

// Enabled reports whether passkeys are configured.
func (c Config) Enabled() bool { return strings.TrimSpace(c.RPID) != "" }

// ConfigFromEnv reads WEBAUTHN_RP_ID, WEBAUTHN_RP_ORIGINS and WEBAUTHN_RP_DISPLAY_NAME.
// Origins must be listed explicitly; production requires https origins.
func ConfigFromEnv(getenv func(string) string, production bool) (Config, error) {
	cfg := Config{
		RPID:          strings.TrimSpace(getenv("WEBAUTHN_RP_ID")),
		RPDisplayName: strings.TrimSpace(getenv("WEBAUTHN_RP_DISPLAY_NAME")),
	}
	for _, origin := range strings.Split(getenv("WEBAUTHN_RP_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			cfg.Origins = append(cfg.Origins, origin)
		}
	}
	if !cfg.Enabled() {
		if len(cfg.Origins) > 0 {
			return Config{}, errors.New("WEBAUTHN_RP_ORIGINS is set but WEBAUTHN_RP_ID is empty")
		}
		return cfg, nil
	}
	if cfg.RPDisplayName == "" {
		cfg.RPDisplayName = "Linchpin"
	}
	if len(cfg.Origins) == 0 {
		return Config{}, errors.New("WEBAUTHN_RP_ORIGINS is required when WEBAUTHN_RP_ID is set")
	}
	for _, origin := range cfg.Origins {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.Path != "" {
			return Config{}, fmt.Errorf("WEBAUTHN_RP_ORIGINS: %q is not an origin like https://app.example.com", origin)
		}
		if production && u.Scheme != "https" {
			return Config{}, fmt.Errorf("WEBAUTHN_RP_ORIGINS: %q must use https in production", origin)
		}
		host := u.Hostname()
		if host != cfg.RPID && !strings.HasSuffix(host, "."+cfg.RPID) {
			return Config{}, fmt.Errorf("WEBAUTHN_RP_ORIGINS: %q is not within WEBAUTHN_RP_ID %q", origin, cfg.RPID)
		}
	}
	return cfg, nil
}

// User identifies the person enrolling. ID is the immutable user UUID and becomes the user handle.
type User struct {
	ID    string
	Email string
	Name  string
}

// Summary is the display metadata returned to the owner. It contains no credential material.
type Summary struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// Ceremony is pending begin/finish state.
type Ceremony struct {
	ID          string
	Purpose     string
	UserID      string
	BindingHash string
	Session     webauthn.SessionData
	ExpiresAt   time.Time
}

// StoredCredential is one enrolled passkey.
type StoredCredential struct {
	ID         string
	UserID     string
	Label      string
	Credential webauthn.Credential
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// Store persists ceremonies and credentials.
type Store interface {
	// CreateCeremony drops expired ceremonies, replaces the user's pending enrollment, and refuses
	// a login ceremony with ErrBusy once maxOutstandingLogins are pending.
	CreateCeremony(ctx context.Context, c *Ceremony, maxOutstandingLogins int) error
	// ConsumeCeremony atomically deletes and returns the matching ceremony, or ErrNotFound.
	ConsumeCeremony(ctx context.Context, id, purpose, bindingHash string) (*Ceremony, error)
	ListCredentials(ctx context.Context, userID string) ([]StoredCredential, error)
	// CredentialOwner returns the owning user ID, or ErrNotFound.
	CredentialOwner(ctx context.Context, credentialID []byte) (string, error)
	// CreateCredential inserts the credential, returning ErrDuplicate or ErrLimit.
	CreateCredential(ctx context.Context, c *StoredCredential, maxPerUser int) error
	// UpdateCredentialAfterLogin saves counter/flag changes, or returns ErrNotFound if revoked meanwhile.
	UpdateCredentialAfterLogin(ctx context.Context, userID string, c webauthn.Credential, usedAt time.Time) error
	// DeleteCredential removes the user's passkey, or returns ErrNotFound.
	DeleteCredential(ctx context.Context, userID, id string) error
}

// Service runs passkey ceremonies.
type Service struct {
	wa    *webauthn.WebAuthn
	store Store
	now   func() time.Time
}

// NewService validates cfg and returns a service. cfg must be Enabled.
func NewService(cfg Config, store Store) (*Service, error) {
	if !cfg.Enabled() {
		return nil, errors.New("passkeys are not configured")
	}
	if cfg.RPDisplayName == "" {
		cfg.RPDisplayName = "Linchpin"
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:                  cfg.RPID,
		RPDisplayName:         cfg.RPDisplayName,
		RPOrigins:             cfg.Origins,
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: timeout, TimeoutUVD: timeout},
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: timeout, TimeoutUVD: timeout},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("configure webauthn: %w", err)
	}
	return &Service{wa: wa, store: store, now: time.Now}, nil
}

// BeginLogin starts a discoverable (username-less) login. The returned token must be sent back
// with the assertion; it is the only handle on the ceremony.
func (s *Service) BeginLogin(ctx context.Context) (*protocol.CredentialAssertion, string, error) {
	assertion, session, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", fmt.Errorf("begin passkey login: %w", err)
	}
	token, err := s.newCeremony(ctx, PurposeLogin, "", session)
	if err != nil {
		return nil, "", err
	}
	return assertion, token, nil
}

// FinishLogin verifies an assertion and returns the authenticated user ID.
func (s *Service) FinishLogin(ctx context.Context, token string, credential []byte) (string, error) {
	ceremony, err := s.consume(ctx, token, PurposeLogin)
	if err != nil {
		return "", err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(credential)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrVerification, err)
	}

	var internalErr error
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		handleID, err := uuid.FromBytes(userHandle)
		if err != nil {
			return nil, err
		}
		owner, err := s.store.CredentialOwner(ctx, rawID)
		if err != nil {
			if !errors.Is(err, ErrNotFound) {
				internalErr = err
			}
			return nil, err
		}
		if owner != handleID.String() {
			return nil, errors.New("credential does not belong to user handle")
		}
		stored, err := s.store.ListCredentials(ctx, owner)
		if err != nil {
			internalErr = err
			return nil, err
		}
		return newWebUser(User{ID: owner}, stored), nil
	}

	user, cred, err := s.wa.ValidatePasskeyLogin(handler, ceremony.Session, parsed)
	if internalErr != nil {
		return "", internalErr
	}
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrVerification, err)
	}
	// A counter that went backwards means a cloned authenticator. Synced passkeys report 0 and
	// never set this flag.
	if cred.Authenticator.CloneWarning {
		return "", fmt.Errorf("%w: sign counter regressed", ErrVerification)
	}
	owner, ok := user.(*webUser)
	if !ok {
		return "", fmt.Errorf("unexpected webauthn user type %T", user)
	}
	userID := owner.user.ID
	if err := s.store.UpdateCredentialAfterLogin(ctx, userID, *cred, s.now().UTC()); err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("%w: credential revoked", ErrVerification)
		}
		return "", fmt.Errorf("save passkey use: %w", err)
	}
	return userID, nil
}

// BeginRegistration starts enrollment for an already verified user.
func (s *Service) BeginRegistration(ctx context.Context, user User) (*protocol.CredentialCreation, string, error) {
	if _, err := uuid.Parse(user.ID); err != nil {
		return nil, "", fmt.Errorf("invalid user id: %w", err)
	}
	stored, err := s.store.ListCredentials(ctx, user.ID)
	if err != nil {
		return nil, "", fmt.Errorf("list passkeys: %w", err)
	}
	if len(stored) >= MaxPasskeysPerUser {
		return nil, "", ErrLimit
	}
	wu := newWebUser(user, stored)
	exclusions := make([]protocol.CredentialDescriptor, 0, len(stored))
	for _, c := range wu.creds {
		exclusions = append(exclusions, c.Descriptor())
	}
	creation, session, err := s.wa.BeginRegistration(wu, webauthn.WithExclusions(exclusions))
	if err != nil {
		return nil, "", fmt.Errorf("begin passkey registration: %w", err)
	}
	token, err := s.newCeremony(ctx, PurposeRegistration, user.ID, session)
	if err != nil {
		return nil, "", err
	}
	return creation, token, nil
}

// FinishRegistration verifies the attestation and stores the passkey for user.
func (s *Service) FinishRegistration(ctx context.Context, user User, token string, credential []byte, label string) (*Summary, error) {
	label = strings.TrimSpace(label)
	if len([]rune(label)) > MaxLabelLength {
		return nil, ErrInvalidLabel
	}
	if label == "" {
		label = "Passkey"
	}
	ceremony, err := s.consume(ctx, token, PurposeRegistration)
	if err != nil {
		return nil, err
	}
	if ceremony.UserID != user.ID {
		return nil, fmt.Errorf("%w: ceremony belongs to another user", ErrVerification)
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(credential)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrVerification, err)
	}
	stored, err := s.store.ListCredentials(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}
	cred, err := s.wa.CreateCredential(newWebUser(user, stored), ceremony.Session, parsed)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrVerification, err)
	}
	record := &StoredCredential{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Label:      label,
		Credential: *cred,
		CreatedAt:  s.now().UTC(),
	}
	if err := s.store.CreateCredential(ctx, record, MaxPasskeysPerUser); err != nil {
		return nil, err
	}
	return &Summary{ID: record.ID, Label: record.Label, CreatedAt: record.CreatedAt}, nil
}

// List returns display metadata for the user's own passkeys.
func (s *Service) List(ctx context.Context, userID string) ([]Summary, error) {
	stored, err := s.store.ListCredentials(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}
	out := make([]Summary, 0, len(stored))
	for _, c := range stored {
		out = append(out, Summary{ID: c.ID, Label: c.Label, CreatedAt: c.CreatedAt, LastUsedAt: c.LastUsedAt})
	}
	return out, nil
}

// Delete removes one of the user's passkeys.
func (s *Service) Delete(ctx context.Context, userID, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return ErrNotFound
	}
	return s.store.DeleteCredential(ctx, userID, id)
}

func (s *Service) newCeremony(ctx context.Context, purpose, userID string, session *webauthn.SessionData) (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", fmt.Errorf("generate ceremony secret: %w", err)
	}
	ceremony := &Ceremony{
		ID:          uuid.NewString(),
		Purpose:     purpose,
		UserID:      userID,
		BindingHash: bindingHash(secret),
		Session:     *session,
		ExpiresAt:   session.Expires,
	}
	if err := s.store.CreateCeremony(ctx, ceremony, MaxOutstandingLogins); err != nil {
		if errors.Is(err, ErrBusy) {
			return "", err
		}
		return "", fmt.Errorf("save passkey ceremony: %w", err)
	}
	return ceremony.ID + "." + base64.RawURLEncoding.EncodeToString(secret), nil
}

func (s *Service) consume(ctx context.Context, token, purpose string) (*Ceremony, error) {
	id, encodedSecret, ok := strings.Cut(token, ".")
	if !ok {
		return nil, fmt.Errorf("%w: malformed ceremony token", ErrVerification)
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("%w: malformed ceremony token", ErrVerification)
	}
	secret, err := base64.RawURLEncoding.DecodeString(encodedSecret)
	if err != nil || len(secret) != 32 {
		return nil, fmt.Errorf("%w: malformed ceremony token", ErrVerification)
	}
	ceremony, err := s.store.ConsumeCeremony(ctx, id, purpose, bindingHash(secret))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("%w: unknown or used ceremony", ErrVerification)
		}
		return nil, fmt.Errorf("consume passkey ceremony: %w", err)
	}
	if !ceremony.ExpiresAt.After(s.now()) {
		return nil, fmt.Errorf("%w: ceremony expired", ErrVerification)
	}
	return ceremony, nil
}

func bindingHash(secret []byte) string {
	sum := sha256.Sum256(secret)
	return hex.EncodeToString(sum[:])
}

type webUser struct {
	user  User
	creds []webauthn.Credential
}

func newWebUser(user User, stored []StoredCredential) *webUser {
	creds := make([]webauthn.Credential, 0, len(stored))
	for _, c := range stored {
		creds = append(creds, c.Credential)
	}
	return &webUser{user: user, creds: creds}
}

// WebAuthnID is the 16-byte user UUID, so the handle carries no personal data.
func (u *webUser) WebAuthnID() []byte {
	id := uuid.MustParse(u.user.ID)
	return id[:]
}

func (u *webUser) WebAuthnName() string {
	if u.user.Email != "" {
		return u.user.Email
	}
	return u.user.ID
}

func (u *webUser) WebAuthnDisplayName() string {
	if u.user.Name != "" {
		return u.user.Name
	}
	return u.WebAuthnName()
}

func (u *webUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

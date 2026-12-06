package passkeytest

import (
	"bytes"
	"context"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/lawyerlabs/linchpin/internal/passkey"
)

// MemStore is an in-memory passkey.Store with the same single-use semantics as GORMRepository.
// The Fail* fields inject persistence errors.
type MemStore struct {
	mu          sync.Mutex
	Ceremonies  map[string]passkey.Ceremony
	Creds       []passkey.StoredCredential
	FailCreate  error
	FailUpdate  error
	FailConsume error
}

// NewMemStore returns an empty store.
func NewMemStore() *MemStore { return &MemStore{Ceremonies: map[string]passkey.Ceremony{}} }

func (m *MemStore) CreateCeremony(_ context.Context, c *passkey.Ceremony, maxLogins int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := 0
	for id, existing := range m.Ceremonies {
		if c.Purpose == passkey.PurposeRegistration && existing.UserID == c.UserID {
			delete(m.Ceremonies, id)
		}
		if existing.Purpose == passkey.PurposeLogin {
			pending++
		}
	}
	if c.Purpose == passkey.PurposeLogin && pending >= maxLogins {
		return passkey.ErrBusy
	}
	m.Ceremonies[c.ID] = *c
	return nil
}

func (m *MemStore) ConsumeCeremony(_ context.Context, id, purpose, binding string) (*passkey.Ceremony, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailConsume != nil {
		return nil, m.FailConsume
	}
	c, ok := m.Ceremonies[id]
	if !ok || c.Purpose != purpose || c.BindingHash != binding {
		return nil, passkey.ErrNotFound
	}
	delete(m.Ceremonies, id)
	return &c, nil
}

func (m *MemStore) ListCredentials(_ context.Context, userID string) ([]passkey.StoredCredential, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []passkey.StoredCredential
	for _, c := range m.Creds {
		if c.UserID == userID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *MemStore) CredentialOwner(_ context.Context, id []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.Creds {
		if bytes.Equal(c.Credential.ID, id) {
			return c.UserID, nil
		}
	}
	return "", passkey.ErrNotFound
}

func (m *MemStore) CreateCredential(_ context.Context, c *passkey.StoredCredential, maxPerUser int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailCreate != nil {
		return m.FailCreate
	}
	count := 0
	for _, existing := range m.Creds {
		if bytes.Equal(existing.Credential.ID, c.Credential.ID) {
			return passkey.ErrDuplicate
		}
		if existing.UserID == c.UserID {
			count++
		}
	}
	if count >= maxPerUser {
		return passkey.ErrLimit
	}
	m.Creds = append(m.Creds, *c)
	return nil
}

func (m *MemStore) UpdateCredentialAfterLogin(_ context.Context, userID string, cred webauthn.Credential, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailUpdate != nil {
		return m.FailUpdate
	}
	for i, c := range m.Creds {
		if bytes.Equal(c.Credential.ID, cred.ID) && c.UserID == userID {
			m.Creds[i].Credential = cred
			m.Creds[i].LastUsedAt = &at
			return nil
		}
	}
	return passkey.ErrNotFound
}

func (m *MemStore) DeleteCredential(_ context.Context, userID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, c := range m.Creds {
		if c.ID == id && c.UserID == userID {
			m.Creds = append(m.Creds[:i], m.Creds[i+1:]...)
			return nil
		}
	}
	return passkey.ErrNotFound
}

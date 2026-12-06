// Package passkeytest provides a software WebAuthn authenticator for tests. It produces real
// "none" attestations and ES256 assertions, so tests exercise the full server-side verification.
// It is test-only: nothing in the API binary imports it.
package passkeytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

const (
	flagUP = 0x01
	flagUV = 0x04
	flagBE = 0x08
	flagBS = 0x10
	flagAT = 0x40
)

// Authenticator is a virtual platform authenticator holding discoverable credentials.
type Authenticator struct {
	// Origin is the client origin written into clientDataJSON.
	Origin string
	// RPID overrides the RP ID hashed into authenticator data; empty uses the request's RP ID.
	RPID string
	// SkipUV omits the user-verified flag.
	SkipUV bool
	// Synced marks credentials backup-eligible and keeps the sign counter at zero, like a synced passkey.
	Synced bool

	creds []*credential
}

type credential struct {
	id         []byte
	key        *ecdsa.PrivateKey
	userHandle []byte
	rpID       string
	counter    uint32
}

// New returns an authenticator for origin.
func New(origin string) *Authenticator { return &Authenticator{Origin: origin} }

// Create answers a registration request and returns the JSON body the browser would send.
func (a *Authenticator) Create(options *protocol.CredentialCreation) ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	const idLen = 32
	id := make([]byte, idLen)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	rpID := a.rpID(options.Response.RelyingParty.ID)
	handle, err := userHandle(options.Response.User.ID)
	if err != nil {
		return nil, err
	}
	cred := &credential{id: id, key: key, userHandle: handle, rpID: rpID}

	coseKey, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: padded(key.X.Bytes()), -3: padded(key.Y.Bytes())})
	if err != nil {
		return nil, err
	}
	authData := a.authData(rpID, flagAT, 0)
	authData = append(authData, make([]byte, 16)...) // zero AAGUID
	authData = binary.BigEndian.AppendUint16(authData, idLen)
	authData = append(authData, id...)
	authData = append(authData, coseKey...)

	attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData})
	if err != nil {
		return nil, err
	}
	clientData, err := a.clientData("webauthn.create", options.Response.Challenge)
	if err != nil {
		return nil, err
	}
	a.creds = append(a.creds, cred)
	return json.Marshal(map[string]any{
		"id":    b64(id),
		"rawId": b64(id),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64(clientData),
			"attestationObject": b64(attestation),
			"transports":        []string{"internal"},
		},
	})
}

// Get answers a discoverable login request with the most recently created credential for the RP.
func (a *Authenticator) Get(options *protocol.CredentialAssertion) ([]byte, error) {
	rpID := options.Response.RelyingPartyID
	var cred *credential
	for i := len(a.creds) - 1; i >= 0; i-- {
		if a.creds[i].rpID == rpID {
			cred = a.creds[i]
			break
		}
	}
	if cred == nil {
		return nil, fmt.Errorf("no credential for %s", rpID)
	}
	return a.assert(cred, options.Response.Challenge)
}

// AssertWith signs a login challenge with credential index i, regardless of RP ID.
func (a *Authenticator) AssertWith(i int, options *protocol.CredentialAssertion) ([]byte, error) {
	return a.assert(a.creds[i], options.Response.Challenge)
}

// LastCredentialID returns the newest credential's ID.
func (a *Authenticator) LastCredentialID() []byte { return a.creds[len(a.creds)-1].id }

// SetCounter forces credential i's next counter base (to simulate a cloned authenticator).
func (a *Authenticator) SetCounter(i int, counter uint32) { a.creds[i].counter = counter }

// UserHandle returns credential i's user handle.
func (a *Authenticator) UserHandle(i int) []byte { return a.creds[i].userHandle }

// SetUserHandle overrides credential i's user handle (to simulate a forged assertion).
func (a *Authenticator) SetUserHandle(i int, handle []byte) { a.creds[i].userHandle = handle }

func (a *Authenticator) assert(cred *credential, challenge protocol.URLEncodedBase64) ([]byte, error) {
	counter := uint32(0)
	if !a.Synced {
		cred.counter++
		counter = cred.counter
	}
	authData := a.authData(a.rpID(cred.rpID), 0, counter)
	clientData, err := a.clientData("webauthn.get", challenge)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(append(append([]byte{}, authData...), sha256Sum(clientData)...))
	sig, err := ecdsa.SignASN1(rand.Reader, cred.key, digest[:])
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"id":    b64(cred.id),
		"rawId": b64(cred.id),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64(clientData),
			"authenticatorData": b64(authData),
			"signature":         b64(sig),
			"userHandle":        b64(cred.userHandle),
		},
	})
}

func (a *Authenticator) rpID(requested string) string {
	if a.RPID != "" {
		return a.RPID
	}
	return requested
}

func (a *Authenticator) authData(rpID string, extra byte, counter uint32) []byte {
	flags := byte(flagUP) | extra
	if !a.SkipUV {
		flags |= flagUV
	}
	if a.Synced {
		flags |= flagBE | flagBS
	}
	out := sha256Sum([]byte(rpID))
	out = append(out, flags)
	return binary.BigEndian.AppendUint32(out, counter)
}

func (a *Authenticator) clientData(kind string, challenge protocol.URLEncodedBase64) ([]byte, error) {
	return json.Marshal(map[string]any{
		"type":        kind,
		"challenge":   b64(challenge),
		"origin":      a.Origin,
		"crossOrigin": false,
	})
}

// userHandle accepts the in-process value or the base64url string seen after a JSON round trip.
func userHandle(id any) ([]byte, error) {
	switch v := id.(type) {
	case []byte:
		return v, nil
	case protocol.URLEncodedBase64:
		return v, nil
	case string:
		return base64.RawURLEncoding.DecodeString(v)
	}
	return nil, fmt.Errorf("unsupported user id type %T", id)
}

func sha256Sum(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}

func padded(b []byte) []byte {
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

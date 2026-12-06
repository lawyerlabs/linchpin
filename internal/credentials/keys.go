package credentials

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Operator configuration for the master key. The key is 32 random bytes, base64 encoded.
const (
	EnvMasterKey         = "CREDENTIALS_MASTER_KEY"
	EnvMasterKeyFile     = "CREDENTIALS_MASTER_KEY_FILE"
	EnvMasterKeyVersion  = "CREDENTIALS_MASTER_KEY_VERSION"
	EnvMasterKeyPrevious = "CREDENTIALS_MASTER_KEY_PREVIOUS"
	keySize              = 32
)

// ErrNotConfigured means the operator has not supplied a master key.
var ErrNotConfigured = errors.New("credential store not configured")

// MasterKeys holds the current operator master key and, during a rotation, the previous one.
type MasterKeys struct {
	current int
	keys    map[int][]byte
}

// LoadMasterKeys reads the master keys from the environment. It returns nil and no error when
// no key is configured: the server then runs with the credential store turned off.
func LoadMasterKeys(getenv func(string) string, readFile func(string) ([]byte, error)) (*MasterKeys, error) {
	raw := strings.TrimSpace(getenv(EnvMasterKey))
	if path := strings.TrimSpace(getenv(EnvMasterKeyFile)); raw == "" && path != "" {
		content, err := readFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", EnvMasterKeyFile, err)
		}
		raw = strings.TrimSpace(string(content))
	}
	if raw == "" {
		return nil, nil
	}

	version := 1
	if value := strings.TrimSpace(getenv(EnvMasterKeyVersion)); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			return nil, fmt.Errorf("%s must be a positive integer", EnvMasterKeyVersion)
		}
		version = parsed
	}
	current, err := decodeKey(EnvMasterKey, raw)
	if err != nil {
		return nil, err
	}
	keys := &MasterKeys{current: version, keys: map[int][]byte{version: current}}

	if previous := strings.TrimSpace(getenv(EnvMasterKeyPrevious)); previous != "" {
		if version == 1 {
			return nil, fmt.Errorf("%s needs %s of 2 or more", EnvMasterKeyPrevious, EnvMasterKeyVersion)
		}
		key, err := decodeKey(EnvMasterKeyPrevious, previous)
		if err != nil {
			return nil, err
		}
		keys.keys[version-1] = key
	}
	return keys, nil
}

// LoadMasterKeysFromEnv reads the master keys from the process environment.
func LoadMasterKeysFromEnv() (*MasterKeys, error) {
	return LoadMasterKeys(os.Getenv, os.ReadFile)
}

func decodeKey(name, value string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != keySize {
		return nil, fmt.Errorf("%s must be %d bytes, base64 encoded", name, keySize)
	}
	return key, nil
}

// Current returns the version that new data keys are wrapped with.
func (m *MasterKeys) Current() int {
	return m.current
}

func (m *MasterKeys) key(version int) ([]byte, error) {
	key, ok := m.keys[version]
	if !ok {
		return nil, fmt.Errorf("master key version %d is not configured", version)
	}
	return key, nil
}

// randReader is the entropy source; tests replace it to exercise failure paths.
var randReader io.Reader = rand.Reader

// newKey returns a fresh random data key.
func newKey() ([]byte, error) {
	key := make([]byte, keySize)
	if _, err := io.ReadFull(randReader, key); err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	return key, nil
}

// seal encrypts plaintext with AES-256-GCM. The additional data binds the ciphertext to its
// row, so a value copied to another tenant, provider or field fails to open.
func seal(key, plaintext []byte, additional string) (ciphertext, nonce []byte, err error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(randReader, nonce); err != nil {
		return nil, nil, fmt.Errorf("generate nonce: %w", err)
	}
	return gcm.Seal(nil, nonce, plaintext, []byte(additional)), nonce, nil
}

func open(key, ciphertext, nonce []byte, additional string) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("decrypt credential: invalid nonce")
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(additional))
	if err != nil {
		return nil, errors.New("decrypt credential: authentication failed")
	}
	return plaintext, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("credential cipher: %w", err)
	}
	return cipher.NewGCM(block)
}

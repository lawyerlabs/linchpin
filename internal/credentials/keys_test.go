package credentials

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func testKey(fill byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, keySize))
}

func envOf(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func noFile(string) ([]byte, error) { return nil, errors.New("no file") }

func TestLoadMasterKeys(t *testing.T) {
	t.Run("returns nil when nothing is configured", func(t *testing.T) {
		keys, err := LoadMasterKeys(envOf(nil), noFile)
		require.NoError(t, err)
		require.Nil(t, keys)
	})

	t.Run("reads the key from the environment with version 1 by default", func(t *testing.T) {
		keys, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(1)}), noFile)
		require.NoError(t, err)
		require.Equal(t, 1, keys.Current())
		key, err := keys.key(1)
		require.NoError(t, err)
		require.Equal(t, bytes.Repeat([]byte{1}, keySize), key)
	})

	t.Run("reads the key from a file", func(t *testing.T) {
		keys, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKeyFile: "/run/secrets/key"}), func(path string) ([]byte, error) {
			require.Equal(t, "/run/secrets/key", path)
			return []byte(testKey(2) + "\n"), nil
		})
		require.NoError(t, err)
		require.Equal(t, 1, keys.Current())
	})

	t.Run("reports an unreadable key file", func(t *testing.T) {
		_, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKeyFile: "/missing"}), noFile)
		require.ErrorContains(t, err, EnvMasterKeyFile)
	})

	t.Run("rejects a bad version", func(t *testing.T) {
		_, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(1), EnvMasterKeyVersion: "zero"}), noFile)
		require.ErrorContains(t, err, EnvMasterKeyVersion)
		_, err = LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(1), EnvMasterKeyVersion: "0"}), noFile)
		require.ErrorContains(t, err, EnvMasterKeyVersion)
	})

	t.Run("rejects a key of the wrong size or encoding", func(t *testing.T) {
		_, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: base64.StdEncoding.EncodeToString([]byte("short"))}), noFile)
		require.ErrorContains(t, err, "32 bytes")
		_, err = LoadMasterKeys(envOf(map[string]string{EnvMasterKey: "not base64!"}), noFile)
		require.ErrorContains(t, err, "32 bytes")
	})

	t.Run("loads the previous key during a rotation", func(t *testing.T) {
		keys, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(2), EnvMasterKeyVersion: "2", EnvMasterKeyPrevious: testKey(1)}), noFile)
		require.NoError(t, err)
		require.Equal(t, 2, keys.Current())
		previous, err := keys.key(1)
		require.NoError(t, err)
		require.Equal(t, bytes.Repeat([]byte{1}, keySize), previous)
	})

	t.Run("needs a version above 1 for a previous key", func(t *testing.T) {
		_, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(2), EnvMasterKeyPrevious: testKey(1)}), noFile)
		require.ErrorContains(t, err, EnvMasterKeyPrevious)
	})

	t.Run("rejects a bad previous key", func(t *testing.T) {
		_, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(2), EnvMasterKeyVersion: "2", EnvMasterKeyPrevious: "bad"}), noFile)
		require.ErrorContains(t, err, EnvMasterKeyPrevious)
	})

	t.Run("reads the process environment", func(t *testing.T) {
		t.Setenv(EnvMasterKey, testKey(3))
		keys, err := LoadMasterKeysFromEnv()
		require.NoError(t, err)
		require.Equal(t, 1, keys.Current())
	})
}

func TestMasterKeysMissingVersion(t *testing.T) {
	keys := &MasterKeys{current: 1, keys: map[int][]byte{}}
	_, err := keys.key(1)
	require.ErrorContains(t, err, "version 1")
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("entropy unavailable") }

func useRandReader(t *testing.T, reader io.Reader) {
	t.Helper()
	original := randReader
	randReader = reader
	t.Cleanup(func() { randReader = original })
}

func TestSealAndOpen(t *testing.T) {
	key := bytes.Repeat([]byte{7}, keySize)
	ciphertext, nonce, err := seal(key, []byte("secret"), "row-a")
	require.NoError(t, err)
	require.NotContains(t, string(ciphertext), "secret")

	plaintext, err := open(key, ciphertext, nonce, "row-a")
	require.NoError(t, err)
	require.Equal(t, "secret", string(plaintext))

	_, err = open(key, ciphertext, nonce, "row-b")
	require.ErrorContains(t, err, "authentication failed")
	_, err = open(key, ciphertext, []byte("short"), "row-a")
	require.ErrorContains(t, err, "invalid nonce")
	_, err = open([]byte("bad"), ciphertext, nonce, "row-a")
	require.ErrorContains(t, err, "credential cipher")
	_, _, err = seal([]byte("bad"), []byte("secret"), "row-a")
	require.ErrorContains(t, err, "credential cipher")

	useRandReader(t, failingReader{})
	_, _, err = seal(key, []byte("secret"), "row-a")
	require.ErrorContains(t, err, "generate nonce")
	_, err = newKey()
	require.ErrorContains(t, err, "generate key")
}

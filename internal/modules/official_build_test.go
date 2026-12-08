//go:build official

package modules

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOfficialBuildRejectsLicensingOverride(t *testing.T) {
	for _, c := range [][2]string{{"https://licensing.example.invalid", ""}, {"", "a2V5"}, {"https://licensing.example.invalid", "a2V5"}} {
		t.Setenv("LINCHPIN_LICENSING_URL", c[0])
		t.Setenv("LINCHPIN_LICENSING_PUBLIC_KEY", c[1])
		_, _, err := licensingAuthority()
		require.ErrorContains(t, err, "official Linchpin builds use only the official licensing service")
	}
}

func TestOfficialBuildUsesDefaults(t *testing.T) {
	t.Setenv("LINCHPIN_LICENSING_URL", "")
	t.Setenv("LINCHPIN_LICENSING_PUBLIC_KEY", "")
	base, key, err := licensingAuthority()
	require.NoError(t, err)
	require.Equal(t, DefaultLicensingURL, base)
	require.Equal(t, DefaultLicensingPublicKey, key)
}

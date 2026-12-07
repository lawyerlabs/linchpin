package docs

import (
	"net/netip"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The licensing authority's per-IP rate limits hold only if nothing but cloudflared can reach it or set
// X-Forwarded-For: no published port, and a single trusted proxy address.
func TestLicensingComposeKeepsTheAuthorityPrivate(t *testing.T) {
	data, err := os.ReadFile("../deploy/licensing/docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services map[string]struct {
			Ports       []any    `yaml:"ports"`
			Environment []string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatal(err)
	}
	for name, s := range compose.Services {
		if len(s.Ports) > 0 {
			t.Errorf("service %s publishes ports; the licensing stack must be reachable only through the tunnel", name)
		}
	}
	found := false
	for _, e := range compose.Services["licensing"].Environment {
		v, ok := strings.CutPrefix(e, "LINCHPIN_LICENSING_TRUSTED_PROXY_CIDRS=")
		if !ok {
			continue
		}
		found = true
		// ${VAR:-default}: check the default.
		if _, d, ok := strings.Cut(v, ":-"); ok {
			v = strings.TrimSuffix(d, "}")
		}
		p, err := netip.ParsePrefix(v)
		if err != nil || !p.Addr().Is4() || p.Bits() != 32 {
			t.Errorf("trusted proxy %q must be one IPv4 address as a /32, never a range", v)
		}
	}
	if !found {
		t.Error("licensing service must set LINCHPIN_LICENSING_TRUSTED_PROXY_CIDRS")
	}
}

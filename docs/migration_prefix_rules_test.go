package docs

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var migrationPrefixPattern = regexp.MustCompile(`^(\d{3})_`)

// Legacy duplicate 068_ migrations already exist and were applied in live schemas.
// cmd/migrate tracks schema_migrations.version by full filename stem, so both are
// safe and must not be renamed; 069+ and any third 068_* migration must remain unique.
var grandfathered068MigrationStems = map[string]bool{
	"068_bank_transfer_matches": true,
	"068_registry_releases":     true,
}

func TestMigrationsHaveMatchingPairsAndUniquePrefixes(t *testing.T) {
	migrationsDir := filepath.Join("..", "migrations")
	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		t.Fatalf("read %s: %v", migrationsDir, err)
	}

	type pair struct {
		up   bool
		down bool
	}
	stems := make(map[string]*pair)

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			t.Fatalf("unexpected directory inside %s: %s", migrationsDir, name)
		}

		var stem string
		isUp := false
		switch {
		case strings.HasSuffix(name, ".up.sql"):
			stem = strings.TrimSuffix(name, ".up.sql")
			isUp = true
		case strings.HasSuffix(name, ".down.sql"):
			stem = strings.TrimSuffix(name, ".down.sql")
		default:
			t.Fatalf("unexpected non-migration file in %s: %s", migrationsDir, name)
		}

		if !migrationPrefixPattern.MatchString(stem) {
			t.Fatalf("migration %s must begin with a 3-digit prefix (NNN_name)", name)
		}

		p := stems[stem]
		if p == nil {
			p = &pair{}
			stems[stem] = p
		}
		if isUp {
			p.up = true
		} else {
			p.down = true
		}
	}

	if len(stems) == 0 {
		t.Fatalf("no migrations found in %s", migrationsDir)
	}

	byPrefix := make(map[string][]string)
	for stem, p := range stems {
		if !p.up || !p.down {
			t.Fatalf("migration %s must have both .up.sql and .down.sql (up=%v, down=%v)", stem, p.up, p.down)
		}
		prefix := stem[:3]
		byPrefix[prefix] = append(byPrefix[prefix], stem)
	}

	prefixes := make([]string, 0, len(byPrefix))
	for prefix := range byPrefix {
		prefixes = append(prefixes, prefix)
	}
	sort.Strings(prefixes)

	for _, prefix := range prefixes {
		group := byPrefix[prefix]
		sort.Strings(group)

		if prefix == "068" {
			if len(group) != len(grandfathered068MigrationStems) {
				t.Fatalf("migration prefix 068 must contain only the %d grandfathered stems, got %v", len(grandfathered068MigrationStems), group)
			}
			for _, stem := range group {
				if !grandfathered068MigrationStems[stem] {
					t.Fatalf("unexpected migration with grandfathered prefix 068: %s", stem)
				}
			}
			continue
		}

		if len(group) > 1 {
			t.Fatalf("duplicate migration prefix %s: %v", prefix, group)
		}
	}
}

//go:build integration

package modules

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"maps"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// unboundInstallation clears the singleton installation binding and Installed for one test, restoring both after.
func unboundInstallation(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testutil.SetupTestDB(t)
	ctx := context.Background()
	var saved string
	require.NoError(t, db.QueryRow(ctx, "SELECT COALESCE((SELECT installation_id::text FROM public.module_installation),'')").Scan(&saved))
	_, err := db.Exec(ctx, "DELETE FROM public.module_installation")
	require.NoError(t, err)
	installed := maps.Clone(Installed)
	clear(Installed)
	t.Cleanup(func() {
		clear(Installed)
		maps.Copy(Installed, installed)
		_, _ = db.Exec(context.Background(), "DELETE FROM public.module_installation")
		if saved != "" {
			_, _ = db.Exec(context.Background(), "INSERT INTO public.module_installation(singleton,installation_id) VALUES(true,$1)", saved)
		}
	})
	for _, k := range []string{"LINCHPIN_LICENSING_URL", "LINCHPIN_LICENSING_PUBLIC_KEY", "LINCHPIN_INSTALLATION_ID", "LINCHPIN_INSTALLATION_TOKEN"} {
		t.Setenv(k, "")
	}
	return db
}

func TestOpenLicensingDefaultsAndGeneratedInstallation(t *testing.T) {
	db := unboundInstallation(t)
	ctx := t.Context()
	l, err := OpenLicensing(ctx, db)
	require.NoError(t, err)
	require.Equal(t, DefaultLicensingURL, l.base)
	require.Equal(t, DefaultLicensingPublicKey, base64.StdEncoding.EncodeToString(l.key))
	require.NoError(t, uuid.Validate(l.installation))
	require.Len(t, l.token, 43, "a credential is generated when none is set")

	again, err := OpenLicensing(ctx, db)
	require.NoError(t, err)
	require.Equal(t, l.installation, again.installation, "a restart reuses the stored ID")

	t.Setenv("LINCHPIN_INSTALLATION_ID", l.installation)
	_, err = OpenLicensing(ctx, db)
	require.NoError(t, err)
	t.Setenv("LINCHPIN_INSTALLATION_ID", uuid.NewString())
	_, err = OpenLicensing(ctx, db)
	require.ErrorContains(t, err, "must match")
}

func TestOpenLicensingOverrideAndGate(t *testing.T) {
	db := unboundInstallation(t)
	ctx := t.Context()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	installation := uuid.NewString()
	t.Setenv("LINCHPIN_LICENSING_URL", "https://licensing.example.invalid/")
	t.Setenv("LINCHPIN_LICENSING_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))
	t.Setenv("LINCHPIN_INSTALLATION_ID", installation)
	t.Setenv("LINCHPIN_INSTALLATION_TOKEN", "0123456789abcdef0123456789abcdef")
	mod := moduleapi.Module{ID: "test-" + uuid.NewString(), Version: "1", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}}}
	Installed.Register(mod)
	defer db.Exec(context.Background(), "DELETE FROM public.module_requirements WHERE module_id=$1", mod.ID)
	_, err = OpenLicensing(ctx, db)
	require.ErrorContains(t, err, "run the matching migrator", "binding still checks installed modules' migrations")
	require.NoError(t, Migrate(ctx, db))
	defer db.Exec(context.Background(), "DELETE FROM public.module_migrations WHERE module_id=$1", mod.ID)

	l, err := OpenLicensing(ctx, db)
	require.NoError(t, err)
	require.Equal(t, "https://licensing.example.invalid", l.base)
	require.Equal(t, installation, l.installation)
	u := l.Unlock()
	require.Equal(t, installation, u.Installation())
	require.Equal(t, l.base, u.base)
	require.Equal(t, pub, u.key)

	a, err := l.Access(ctx, testutil.CreateTestTenant(t, db).ID, mod.ID)
	require.NoError(t, err)
	require.Equal(t, Access{}, a, "an installed module with no receipt is denied")
}

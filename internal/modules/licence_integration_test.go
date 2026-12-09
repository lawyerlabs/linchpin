//go:build integration

package modules

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceActivationAndOfflineAccess(t *testing.T) {
	db := testutil.SetupTestDB(t)
	workspace := testutil.CreateTestTenant(t, db).ID
	actor := uuid.NewString()
	ctx := t.Context()
	_, err := db.Exec(ctx, "INSERT INTO public.users(id,name,email,password_hash) VALUES($1,'module test',$2,'unused')", actor, actor+"@example.invalid")
	require.NoError(t, err)
	defer db.Exec(ctx, "DELETE FROM public.users WHERE id=$1", actor)
	defer db.Exec(ctx, "DELETE FROM public.tenant_modules WHERE tenant_id=$1", workspace)
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	mod := moduleapi.Module{ID: "test-" + uuid.NewString(), Version: "1", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}}}
	Installed.Register(mod)
	defer delete(Installed, mod.ID)
	defer db.Exec(ctx, "DELETE FROM public.module_requirements WHERE module_id=$1", mod.ID)
	scope := Scope{Installation: uuid.NewString(), Workspace: workspace, Module: mod.ID}
	now := time.Now().Unix()
	g := Grant{Scope: scope, Active: true, Revision: 1, Issued: now, Expires: now + 300, Perpetual: false}
	sign := func() string { receipt, err := Sign(key, g); require.NoError(t, err); return receipt }
	var response atomic.Value
	response.Store("")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receipt := response.Load().(string)
		if receipt == "" {
			w.WriteHeader(503)
			return
		}
		w.Write([]byte(receipt))
	}))
	defer srv.Close()
	l := Licensing{db, scope.Installation, srv.URL, "credential", pub, srv.Client()}
	access := func(read, write bool) {
		a, err := l.Access(ctx, workspace, mod.ID)
		require.NoError(t, err)
		require.Equal(t, read, a.Read)
		require.Equal(t, write, a.Write)
	}
	access(false, false)
	response.Store(sign())
	require.ErrorIs(t, l.Enable(ctx, workspace, mod.ID, actor, true), ErrModuleAdminRequired)
	_, err = db.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES($1,$2,'admin')", workspace, actor)
	require.NoError(t, err)
	defer db.Exec(ctx, "DELETE FROM public.tenant_users WHERE tenant_id=$1 AND user_id=$2", workspace, actor)
	require.NoError(t, l.Enable(ctx, workspace, mod.ID, actor, true))
	access(true, true)
	a, err := l.Access(ctx, uuid.NewString(), mod.ID)
	require.NoError(t, err)
	require.False(t, a.Read)
	response.Store("")
	require.Error(t, l.Refresh(ctx, workspace, mod.ID))
	access(true, true)
	g.Issued = now - 60
	g.Expires = now - 1
	_, err = db.Exec(ctx, "UPDATE public.tenant_modules SET receipt=$1 WHERE tenant_id=$2", sign(), workspace)
	require.NoError(t, err)
	access(true, false)
	g.Revision++
	g.Expires = now + 300
	g.Active = false
	response.Store(sign())
	require.NoError(t, l.Refresh(ctx, workspace, mod.ID))
	access(true, false)
	g.Revision++
	g.Active = true
	response.Store(sign())
	require.NoError(t, l.Refresh(ctx, workspace, mod.ID))
	access(true, true)
	require.NoError(t, l.Enable(ctx, workspace, mod.ID, actor, false))
	access(false, false)
}

func TestPerpetualAssistantEnableAndHeartbeat(t *testing.T) {
	db := testutil.SetupTestDB(t)
	workspace := testutil.CreateTestTenant(t, db).ID
	actor := uuid.NewString()
	ctx := t.Context()
	_, err := db.Exec(ctx, "INSERT INTO public.users(id,name,email,password_hash) VALUES($1,'module test',$2,'unused')", actor, actor+"@example.invalid")
	require.NoError(t, err)
	defer db.Exec(ctx, "DELETE FROM public.users WHERE id=$1", actor)
	_, err = db.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES($1,$2,'owner')", workspace, actor)
	require.NoError(t, err)
	defer db.Exec(ctx, "DELETE FROM public.tenant_users WHERE tenant_id=$1 AND user_id=$2", workspace, actor)
	defer db.Exec(ctx, "DELETE FROM public.tenant_modules WHERE tenant_id=$1", workspace)
	if _, ok := Installed[PerpetualModule]; !ok {
		Installed.Register(moduleapi.Module{ID: PerpetualModule, Version: "1", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}}})
		defer delete(Installed, PerpetualModule)
	}
	defer db.Exec(ctx, "DELETE FROM public.module_requirements WHERE module_id=$1", PerpetualModule)
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	installation := uuid.NewString()
	receipt, err := Sign(key, Grant{Scope: Scope{Installation: installation, Workspace: workspace, Module: PerpetualModule}, Active: true, Revision: 1, Issued: time.Now().Add(-2 * time.Hour).Unix(), Expires: 0, Perpetual: true})
	require.NoError(t, err)
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), workspace) {
			// Other tests and packages share the CI database and leave enabled rows behind.
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		calls.Add(1)
		w.Write([]byte(receipt))
	}))
	defer srv.Close()
	l := Licensing{db, installation, srv.URL, "credential", pub, srv.Client()}
	require.NoError(t, l.Enable(ctx, workspace, PerpetualModule, actor, true))
	a, err := l.Access(ctx, workspace, PerpetualModule)
	require.NoError(t, err)
	require.True(t, a.Write)
	calls.Store(0)
	_ = l.RefreshEnabled(ctx) // other workspaces' rows in the shared database fail against this fake authority
	require.Zero(t, calls.Load(), "the heartbeat does not check a perpetual receipt")
}

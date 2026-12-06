//go:build integration

package modules

import (
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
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
	scope := Scope{uuid.NewString(), workspace, mod.ID}
	now := time.Now().Unix()
	g := Grant{scope, true, 1, now, now + 300, false}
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

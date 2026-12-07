//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// moduleChatHistorySQL mirrors the assistant module's chat-history migration. Core no
// longer creates these tables (ADR-012), so the host test supplies them.
const moduleChatHistorySQL = `
CREATE TABLE IF NOT EXISTS public.chat_conversations (
    id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE CASCADE, agent text NOT NULL, title text NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL, expires_at timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS public.chat_turns (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES public.chat_conversations(id) ON DELETE CASCADE,
    question text NOT NULL, answer text NOT NULL, attachments jsonb);`

func TestModuleHostHistoryAndTasks(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	_, err := pool.Exec(ctx, moduleChatHistorySQL)
	require.NoError(t, err)
	firm := testutil.CreateTestTenant(t, pool)
	var ownerID string
	member := func(role string) context.Context {
		u := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
		if ownerID == "" {
			ownerID = u
		}
		_, err := pool.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES ($1,$2,$3)", firm.ID, u, role)
		require.NoError(t, err)
		claims := createTestClaims(u, "", firm.ID, role)
		claims.TokenKind = auth.TokenKindAccessToken
		return contextWithClaims(ctx, claims)
	}
	owner, other, outsider := member("owner"), member("owner"), member("viewer")
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	h := &Handlers{chatHistory: &ai.History{DB: db}, taskRepo: tasks.New(db), tenantService: tenant.NewService(pool)}
	host := moduleHost{h, "assistant"}.AI()

	t.Run("history", func(t *testing.T) {
		history := host.ChatHistory()
		matter := []string{ai.MatterAssistant}
		id, err := history.Append(owner, "", ai.MatterAssistant, "Question one", "Answer one", []moduleapi.Attachment{{Type: "matter", ID: "m1"}})
		require.NoError(t, err)
		require.NoError(t, history.Check(owner, id, matter))
		again, err := history.Append(owner, id, ai.MatterAssistant, "Question two", "Answer two", nil)
		require.NoError(t, err)
		require.Equal(t, id, again)
		msgs, err := history.Messages(owner, id, matter)
		require.NoError(t, err)
		require.Len(t, msgs, 4)
		require.Equal(t, []moduleapi.Attachment{{Type: "matter", ID: "m1"}}, msgs[0].Attachments)

		// Missing, filtered and foreign conversations are all ErrNotFound.
		require.ErrorIs(t, history.Check(owner, uuid.NewString(), matter), moduleapi.ErrNotFound)
		require.ErrorIs(t, history.Check(owner, id, []string{ai.WorkspaceGuide}), moduleapi.ErrNotFound)
		require.ErrorIs(t, history.Check(other, id, matter), moduleapi.ErrNotFound)
		_, err = history.Messages(owner, id, []string{ai.WorkspaceGuide})
		require.ErrorIs(t, err, moduleapi.ErrNotFound)
		_, err = history.Append(owner, id, ai.WorkspaceGuide, "q", "a", nil)
		require.ErrorIs(t, err, moduleapi.ErrNotFound)

		// A non-matching agent deletes nothing.
		require.ErrorIs(t, history.Delete(owner, id, []string{ai.WorkspaceGuide}), moduleapi.ErrNotFound)
		require.ErrorIs(t, history.Delete(other, id, matter), moduleapi.ErrNotFound)
		require.NoError(t, history.Check(owner, id, matter))
		require.NoError(t, history.Delete(owner, id, matter))
		require.ErrorIs(t, history.Check(owner, id, matter), moduleapi.ErrNotFound)
		// A deleted conversation is not recreated.
		_, err = history.Append(owner, id, ai.MatterAssistant, "q", "a", nil)
		require.ErrorIs(t, err, moduleapi.ErrNotFound)
	})

	t.Run("core delete ignores agent", func(t *testing.T) {
		// Core /ai/conversations passes nil agents so a user can delete a conversation
		// saved under an agent ID no longer in ai.Profiles; an empty slice deletes nothing.
		var retired string
		require.NoError(t, pool.QueryRow(ctx, "INSERT INTO public.chat_conversations(id,tenant_id,user_id,agent,title,expires_at) VALUES(gen_random_uuid(),$1,$2,'retired','t',now()+interval '1 day') RETURNING id", firm.ID, ownerID).Scan(&retired))
		deleted, err := h.chatHistory.Delete(ctx, firm.ID, ownerID, retired, []string{})
		require.NoError(t, err)
		require.False(t, deleted)
		deleted, err = h.chatHistory.Delete(ctx, firm.ID, ownerID, retired, nil)
		require.NoError(t, err)
		require.True(t, deleted)
	})

	t.Run("tasks", func(t *testing.T) {
		s := tasks.Scope{Schema: firm.SchemaName, Tenant: firm.ID, Actor: ownerID}
		matters := contacts.NewService(pool)
		h.contactsService = matters
		c, err := matters.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example", ContactType: contacts.ContactTypeCustomer})
		require.NoError(t, err)
		m, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "One")
		require.NoError(t, err)
		b, err := h.taskRepo.SaveBoard(ctx, s, "", "Drafting")
		require.NoError(t, err)
		col, err := h.taskRepo.SaveColumn(ctx, s, tasks.Column{BoardID: b.ID, Name: "Draft"})
		require.NoError(t, err)
		past := time.Now().AddDate(0, 0, -10).Format(time.DateOnly)
		task, err := h.taskRepo.Create(ctx, s, tasks.Task{MatterID: m.ID, BoardID: b.ID, ColumnID: col.ID, Title: "Late draft", DueDate: &past, AssigneeUserID: &s.Actor})
		require.NoError(t, err)

		page, err := host.Tasks().ListMatter(owner, m.ID, 0, 0)
		require.NoError(t, err)
		require.EqualValues(t, 1, page.Total)
		require.Equal(t, "Late draft", page.Items[0].Title)
		require.Equal(t, past, page.Items[0].DueDate)

		overdue, err := host.Tasks().MyDeadlines(owner, "overdue", 0, 0)
		require.NoError(t, err)
		require.Len(t, overdue.Items, 1)
		upcoming, err := host.Tasks().MyDeadlines(owner, "upcoming", 0, 0)
		require.NoError(t, err)
		require.Empty(t, upcoming.Items)
		theirs, err := host.Tasks().MyDeadlines(other, "overdue", 0, 0)
		require.NoError(t, err)
		require.Empty(t, theirs.Items)

		got, err := host.Tasks().Get(owner, task.ID)
		require.NoError(t, err)
		require.Equal(t, m.ID, got.MatterID)
		_, err = host.Tasks().Get(owner, uuid.NewString())
		require.ErrorIs(t, err, moduleapi.ErrNotFound)
		_, err = host.Tasks().ListMatter(owner, uuid.NewString(), 0, 0)
		require.ErrorIs(t, err, moduleapi.ErrNotFound)

		// A restricted matter is hidden from a member without a grant.
		require.NoError(t, matters.SetMatterAccess(ctx, firm.ID, firm.SchemaName, m.ID, ownerID, true, nil))
		_, err = host.Tasks().ListMatter(outsider, m.ID, 0, 0)
		require.ErrorIs(t, err, moduleapi.ErrNotFound)
		_, err = host.Tasks().Get(outsider, task.ID)
		require.ErrorIs(t, err, moduleapi.ErrNotFound)
	})

	t.Run("agent switches", func(t *testing.T) {
		second := testutil.CreateTestTenant(t, pool)
		_, err := h.tenantService.SetChatAgent(ctx, firm.ID, ai.MatterAssistant, false)
		require.NoError(t, err)
		enabled, err := host.AgentEnabled(owner, ai.MatterAssistant)
		require.NoError(t, err)
		require.False(t, enabled)
		enabled, err = host.AgentEnabled(owner, ai.ProductFeedback)
		require.NoError(t, err)
		require.True(t, enabled, "unset agent is enabled")

		// Another workspace's switch does not leak.
		claims := createTestClaims(testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com"), "", second.ID, "owner")
		enabled, err = host.AgentEnabled(contextWithClaims(ctx, claims), ai.MatterAssistant)
		require.NoError(t, err)
		require.True(t, enabled)
	})
}

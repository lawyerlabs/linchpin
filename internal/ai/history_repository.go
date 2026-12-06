package ai

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Conversation summaries contain no tool arguments or actionable proposals.
type Conversation struct {
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updated_at"`
}

// History stores assistant-module conversations for the host (ADR-012). Its tables come
// from the module's migrations, so only use it when the assistant module is installed.
type History struct{ DB *gorm.DB }

func (h History) visible(ctx context.Context, tenant, user string, agents []string) *gorm.DB {
	return h.DB.WithContext(ctx).Table("public.chat_conversations AS c").
		Where("c.tenant_id = ? AND c.user_id = ? AND c.expires_at > now() AND c.agent IN ?", tenant, user, agents)
}

func (h History) List(ctx context.Context, tenant, user string, agents []string) ([]Conversation, error) {
	var conversations []Conversation
	err := h.visible(ctx, tenant, user, agents).Select("c.id, c.agent, c.title, c.updated_at").Order("c.updated_at DESC, c.id").Find(&conversations).Error
	return conversations, err
}

func (h History) Messages(ctx context.Context, tenant, user, id string, agents []string) ([]Message, error) {
	var turns []struct {
		Question, Answer string
		Attachments      []byte
	}
	err := h.visible(ctx, tenant, user, agents).Joins("JOIN public.chat_turns t ON t.conversation_id = c.id").Where("c.id = ?", id).Select("t.question, t.answer, t.attachments").Order("t.id").Find(&turns).Error
	if err != nil {
		return nil, err
	}
	if len(turns) == 0 {
		return nil, pgx.ErrNoRows
	}
	messages := make([]Message, 0, len(turns)*2)
	for _, t := range turns {
		user := Message{Role: "user", Content: t.Question}
		if len(t.Attachments) > 0 {
			if err := json.Unmarshal(t.Attachments, &user.Attachments); err != nil {
				return nil, err
			}
		}
		messages = append(messages, user, Message{Role: "assistant", Content: t.Answer})
	}
	return messages, nil
}

func (h History) Check(ctx context.Context, tenant, user, id string, agents []string) error {
	var count int64
	err := h.visible(ctx, tenant, user, agents).Where("c.id = ?", id).Count(&count).Error
	if err == nil && count == 0 {
		return pgx.ErrNoRows
	}
	return err
}

// Append only completed turns. A stale tab cannot recreate a deleted or expired conversation.
func (h History) Append(ctx context.Context, tenant, user, conversationID, agent, question, answer string, attachments []Attachment) (string, error) {
	id := conversationID
	err := h.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var policy struct{ ChatRetentionDays int }
		if err := tx.Table("public.tenants").Select("chat_retention_days").Clauses(clause.Locking{Strength: "SHARE"}).Where("id = ?", tenant).Take(&policy).Error; err != nil {
			return err
		}
		expiry := gorm.Expr("now()+make_interval(days => ?)", policy.ChatRetentionDays)
		history := tx.Table("public.chat_conversations")
		if id == "" {
			id = uuid.NewString()
			if err := history.Create(map[string]any{"id": id, "tenant_id": tenant, "user_id": user, "agent": agent, "title": gorm.Expr("left(?,100)", question), "expires_at": expiry}).Error; err != nil {
				return err
			}
		} else {
			updated := history.Where("id = ? AND tenant_id = ? AND user_id = ? AND agent = ? AND expires_at > now()", id, tenant, user, agent).Updates(map[string]any{"updated_at": gorm.Expr("now()"), "expires_at": expiry})
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != 1 {
				return pgx.ErrNoRows
			}
		}
		turn := map[string]any{"conversation_id": id, "question": question, "answer": answer}
		if len(attachments) > 0 {
			list, err := json.Marshal(attachments)
			if err != nil {
				return err
			}
			turn["attachments"] = string(list)
		}
		return tx.Table("public.chat_turns").Create(turn).Error
	})
	return id, err
}

// Delete reports whether a conversation was removed. nil agents removes it under any
// agent, including IDs no longer in Profiles; an empty non-nil slice removes nothing.
func (h History) Delete(ctx context.Context, tenant, user, id string, agents []string) (bool, error) {
	q := h.DB.WithContext(ctx).Table("public.chat_conversations").Where("tenant_id = ? AND user_id = ? AND id = ?", tenant, user, id)
	if agents != nil {
		q = q.Where("agent IN ?", agents)
	}
	deleted := q.Delete(nil)
	return deleted.RowsAffected > 0, deleted.Error
}

func (h History) SetRetention(ctx context.Context, tenant string, days int) error {
	if days < 1 || days > 3650 {
		return errors.New("retention must be 1 to 3650 days")
	}
	return h.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("public.tenants").Where("id = ?", tenant).Update("chat_retention_days", days).Error; err != nil {
			return err
		}
		if err := tx.Table("public.chat_conversations").Where("tenant_id = ? AND (expires_at <= now() OR updated_at + make_interval(days => ?) <= now())", tenant, days).Delete(nil).Error; err != nil {
			return err
		}
		return tx.Table("public.chat_conversations").Where("tenant_id = ?", tenant).Update("expires_at", gorm.Expr("updated_at + make_interval(days => ?)", days)).Error
	})
}

// Cleanup runs independently of Finance and reminder job settings.
func (h History) Cleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := h.DB.WithContext(ctx).Table("public.chat_conversations").Where("expires_at <= now()").Delete(nil).Error; err != nil && ctx.Err() == nil {
			slog.Error("Could not purge expired chat history", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

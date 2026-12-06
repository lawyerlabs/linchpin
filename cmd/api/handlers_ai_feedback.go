package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/email"
	"github.com/lawyerlabs/linchpin/internal/feedback"
)

type feedbackDelivery interface {
	Recipient() string
	Send(ctx context.Context, report feedback.Report) error
}

func configureProductFeedback(db *gorm.DB, config *email.SMTPConfig, recipient string) feedbackDelivery {
	service, err := feedback.NewService(feedback.NewRepository(db), &email.DefaultMailSender{}, config, recipient)
	if err != nil {
		log.Warn().Err(err).Msg("Product Feedback delivery is disabled")
	}
	if service == nil {
		return nil
	}
	return service
}

func (h *Handlers) feedbackRecipientAddress() string {
	if h.feedbackDelivery == nil {
		return ""
	}
	return h.feedbackDelivery.Recipient()
}

func (h *Handlers) feedbackAvailable() bool {
	return h.feedbackRecipientAddress() != ""
}

func (h *Handlers) productFeedback(w http.ResponseWriter, r *http.Request, req *ai.ChatRequest) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok || claims.TokenKind != auth.TokenKindAccessToken || claims.UserID == "" {
		respondError(w, http.StatusForbidden, "Product Feedback requires a signed-in user")
		return
	}
	if !h.feedbackAvailable() {
		respondError(w, http.StatusServiceUnavailable, "Product Feedback is unavailable")
		return
	}
	report := feedback.Report{
		ID: req.FeedbackID, TenantID: req.TenantID, UserID: claims.UserID,
		Text: req.Message, Page: req.FeedbackPage,
	}
	if req.FeedbackReply {
		if claims.Email == "" {
			respondError(w, http.StatusBadRequest, "Your account does not have a reply address")
			return
		}
		report.ReplyTo = claims.Email
	}

	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(aiChatWriteWindow))
	switch err := h.feedbackDelivery.Send(r.Context(), report); {
	case errors.Is(err, feedback.ErrInvalidReport):
		respondError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, feedback.ErrChangedReport):
		respondError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, feedback.ErrUncertain):
		respondError(w, http.StatusConflict, feedback.ErrUncertain.Error())
		return
	case errors.Is(err, feedback.ErrRejected):
		respondError(w, http.StatusBadGateway, err.Error())
		return
	case err != nil:
		log.Error().Err(err).Msg("Product Feedback receipt could not be processed")
		respondError(w, http.StatusServiceUnavailable, "Feedback could not be sent. Try again.")
		return
	}

	reply := &ai.ChatReply{Text: "Feedback sent."}
	if acceptsEventStream(r) {
		_ = newSSEWriter(w).event("done", reply)
		return
	}
	respondJSON(w, http.StatusOK, reply)
}

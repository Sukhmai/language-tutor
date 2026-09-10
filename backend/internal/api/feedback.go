package api

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	feedbackv1 "github.com/sukhmai/language-tutor/internal/gen/feedback/v1"
	"github.com/sukhmai/language-tutor/internal/gen/feedback/v1/feedbackv1connect"
)

const maxFeedbackMessageRunes = 4000

var (
	feedbackCategories = map[string]bool{"bug": true, "idea": true, "confusing": true, "other": true}
	feedbackSources    = map[string]bool{"desktop_menu": true, "mobile_sheet": true}
)

type FeedbackHandler struct {
	db        *db.Queries
	analytics *analytics.Client
}

var _ feedbackv1connect.FeedbackServiceHandler = (*FeedbackHandler)(nil)

func (h *FeedbackHandler) SubmitFeedback(ctx context.Context, req *connect.Request[feedbackv1.SubmitFeedbackRequest]) (*connect.Response[feedbackv1.SubmitFeedbackResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	category := strings.TrimSpace(req.Msg.Category)
	message := strings.TrimSpace(req.Msg.Message)
	route := strings.TrimSpace(req.Msg.Route)
	language := strings.TrimSpace(req.Msg.Language)
	source := strings.TrimSpace(req.Msg.Source)
	if err := validateFeedback(category, message, route, language, source); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	feedback, err := h.db.CreateProductFeedback(ctx, db.CreateProductFeedbackParams{
		UserID:   userID,
		Category: category,
		Message:  message,
		Route:    route,
		Language: language,
		Source:   source,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	h.analytics.Capture(userID.String(), "feedback submitted", map[string]any{
		"feedback_id": feedback.ID.String(),
		"category":    category,
		"language":    language,
		"source":      source,
	})

	return connect.NewResponse(&feedbackv1.SubmitFeedbackResponse{
		FeedbackId: feedback.ID.String(),
	}), nil
}

func validateFeedback(category, message, route, language, source string) error {
	if !feedbackCategories[category] {
		return errors.New("invalid feedback category")
	}
	if message == "" {
		return errors.New("feedback message is required")
	}
	if utf8.RuneCountInString(message) > maxFeedbackMessageRunes {
		return errors.New("feedback message is too long")
	}
	if len(route) > 500 || (route != "" && !strings.HasPrefix(route, "/")) {
		return errors.New("invalid feedback route")
	}
	if language == "" || len(language) > 35 {
		return errors.New("invalid feedback language")
	}
	if !feedbackSources[source] {
		return errors.New("invalid feedback source")
	}
	return nil
}

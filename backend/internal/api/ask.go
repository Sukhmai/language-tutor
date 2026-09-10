package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/ask"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	askv1 "github.com/sukhmai/language-tutor/internal/gen/ask/v1"
	"github.com/sukhmai/language-tutor/internal/gen/ask/v1/askv1connect"
	"github.com/sukhmai/language-tutor/internal/omnara"
)

// conversationTTL bounds how long a phrase-ask conversation stays usable. It
// also caps how long an abandoned Omnara agent can still receive input.
const conversationTTL = 30 * time.Minute

// AskHandler backs the selection ribbon's "Ask" mode. It is a thin relay to
// Omnara: assemble grounding context, launch/continue an agent, and hand back
// an opaque conversation token. Tutor replies are streamed by the separate
// /ask/v1/stream endpoint, not returned here.
type AskHandler struct {
	db          *db.Queries
	omnara      *omnara.Client // nil when OMNARA_* is unconfigured
	tokenSecret []byte
	analytics   *analytics.Client
}

var _ askv1connect.AskServiceHandler = (*AskHandler)(nil)

func (h *AskHandler) StartConversation(ctx context.Context, req *connect.Request[askv1.StartConversationRequest]) (*connect.Response[askv1.StartConversationResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if h.omnara == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("ask is not configured"))
	}

	message := strings.TrimSpace(req.Msg.Message)
	if message == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("message is required"))
	}
	if req.Msg.TokenStart < 0 || req.Msg.TokenEnd < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("token range is invalid"))
	}

	textID, err := apiutil.ParseUUID(req.Msg.TextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid text_id"))
	}

	text, err := h.db.GetText(ctx, db.GetTextParams{ID: textID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("text not found"))
	}
	tokens, err := h.db.GetTextTokens(ctx, textID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	sents, _ := h.db.GetTextSentenceTranslations(ctx, textID) // best-effort; absent before translation

	block, err := ask.BuildContextBlock(text, tokens, sents, req.Msg.TokenStart, req.Msg.TokenEnd)
	if err != nil {
		if errors.Is(err, ask.ErrEmptySelection) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	initial := block + "\n\nLEARNER QUESTION: " + message

	agentID, err := h.omnara.CreateAgent(ctx, initial)
	if err != nil {
		return nil, mapOmnaraError(err)
	}

	tok, err := ask.MintConversationToken(h.tokenSecret, ask.ConversationClaims{
		OmnaraAgentID: agentID,
		Sub:           auth.UserIDFromContext(ctx),
		TextID:        req.Msg.TextId,
		TokenStart:    req.Msg.TokenStart,
		TokenEnd:      req.Msg.TokenEnd,
	}, conversationTTL)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	h.analytics.Capture(userID.String(), "ask conversation started", map[string]any{
		"language": text.Language,
		"source":   text.Source,
		"span_len": req.Msg.TokenEnd - req.Msg.TokenStart + 1,
	})

	return connect.NewResponse(&askv1.StartConversationResponse{ConversationToken: tok}), nil
}

func (h *AskHandler) SendMessage(ctx context.Context, req *connect.Request[askv1.SendMessageRequest]) (*connect.Response[askv1.SendMessageResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if h.omnara == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("ask is not configured"))
	}

	claims, err := ask.ParseConversationToken(h.tokenSecret, req.Msg.ConversationToken)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("conversation expired"))
	}
	if claims.Sub != auth.UserIDFromContext(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("not your conversation"))
	}

	message := strings.TrimSpace(req.Msg.Message)
	if message == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("message is required"))
	}

	if err := h.omnara.SendInput(ctx, claims.OmnaraAgentID, message); err != nil {
		return nil, mapOmnaraError(err)
	}

	h.analytics.Capture(userID.String(), "ask message sent", nil)

	return connect.NewResponse(&askv1.SendMessageResponse{}), nil
}

func mapOmnaraError(err error) error {
	switch {
	case errors.Is(err, omnara.ErrAgentNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("conversation expired"))
	case errors.Is(err, omnara.ErrUnavailable):
		return connect.NewError(connect.CodeUnavailable, errors.New("the tutor service is busy"))
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

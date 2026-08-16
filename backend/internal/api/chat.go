package api

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/chat"
	"github.com/sukhmai/language-tutor/internal/db"
	chatv1 "github.com/sukhmai/language-tutor/internal/gen/chat/v1"
	"github.com/sukhmai/language-tutor/internal/gen/chat/v1/chatv1connect"
	"github.com/sukhmai/language-tutor/internal/text"
)

// targetWordCap bounds how many "learning" lemmas are woven into the
// system prompt as target words per turn -- a tuning constant, not an
// architectural one.
const targetWordCap = 8

type ChatHandler struct {
	db   *db.Queries
	rdb  *redis.Client
	chat chat.ChatClient
}

var _ chatv1connect.ChatServiceHandler = (*ChatHandler)(nil)

func (h *ChatHandler) SendMessage(ctx context.Context, req *connect.Request[chatv1.SendMessageRequest]) (*connect.Response[chatv1.SendMessageResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.Content == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("content is required"))
	}

	session, err := h.resolveSession(ctx, userID, req.Msg)
	if err != nil {
		return nil, err
	}

	priorMessages, err := h.db.ListChatMessages(ctx, session.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Persisted for conversational context only -- not analyzed, per the
	// decision that user-authored chat text isn't run through the text
	// pipeline in this version (see plan doc).
	if _, err := h.db.InsertChatMessage(ctx, db.InsertChatMessageParams{
		SessionID: session.ID,
		Role:      db.ChatMessageRoleUser,
		Content:   req.Msg.Content,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	history := make([]chat.Turn, len(priorMessages))
	for i, m := range priorMessages {
		history[i] = chat.Turn{Role: string(m.Role), Content: m.Content}
	}

	learningLemmas, err := h.db.GetLearningLemmas(ctx, db.GetLearningLemmasParams{
		UserID:   userID,
		Language: session.Language,
		Limit:    targetWordCap,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	ceilingRank, err := h.db.GetKnownFrequencyCeiling(ctx, db.GetKnownFrequencyCeilingParams{
		UserID:   userID,
		Language: session.Language,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	systemPrompt := chat.BuildSystemPrompt(session.Language, session.TargetLanguage, learningLemmas, ceilingRank)

	// NOTE: this is where a future verify/rewrite pass (checking the
	// reply's actual lemma coverage against the user's known words and
	// regenerating on drift) would slot in, between Reply and persisting
	// the text row below.
	replyText, err := h.chat.Reply(ctx, systemPrompt, history, req.Msg.Content)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	textRow, err := text.SubmitAndEnqueue(ctx, h.db, h.rdb, db.CreateTextParams{
		UserID:         userID,
		Content:        replyText,
		Language:       session.Language,
		TargetLanguage: session.TargetLanguage,
		Source:         "chat",
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	assistantMsg, err := h.db.InsertChatMessage(ctx, db.InsertChatMessageParams{
		SessionID: session.ID,
		Role:      db.ChatMessageRoleAssistant,
		Content:   replyText,
		TextID:    textRow.ID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&chatv1.SendMessageResponse{
		SessionId:        session.ID.String(),
		AssistantMessage: chatMessageToProto(assistantMsg),
	}), nil
}

func (h *ChatHandler) resolveSession(ctx context.Context, userID pgtype.UUID, req *chatv1.SendMessageRequest) (*db.ChatSession, error) {
	if req.SessionId == "" {
		language := req.Language
		if language == "" {
			language = defaultLanguage
		}
		targetLanguage := req.TargetLanguage
		if targetLanguage == "" {
			targetLanguage = defaultTargetLanguage
		}
		session, err := h.db.CreateChatSession(ctx, db.CreateChatSessionParams{
			UserID:         userID,
			Language:       language,
			TargetLanguage: targetLanguage,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		return session, nil
	}

	sessionID, err := apiutil.ParseUUID(req.SessionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid session_id"))
	}
	session, err := h.db.GetChatSession(ctx, db.GetChatSessionParams{ID: sessionID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return session, nil
}

func (h *ChatHandler) GetChatSession(ctx context.Context, req *connect.Request[chatv1.GetChatSessionRequest]) (*connect.Response[chatv1.GetChatSessionResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("session_id is required"))
	}

	sessionID, err := apiutil.ParseUUID(req.Msg.SessionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid session_id"))
	}

	session, err := h.db.GetChatSession(ctx, db.GetChatSessionParams{ID: sessionID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	messages, err := h.db.ListChatMessages(ctx, session.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	protoMessages := make([]*chatv1.ChatMessage, len(messages))
	for i, m := range messages {
		protoMessages[i] = chatMessageToProto(m)
	}

	return connect.NewResponse(&chatv1.GetChatSessionResponse{
		Id:             session.ID.String(),
		Language:       session.Language,
		TargetLanguage: session.TargetLanguage,
		Messages:       protoMessages,
	}), nil
}

func chatMessageToProto(m *db.ChatMessage) *chatv1.ChatMessage {
	proto := &chatv1.ChatMessage{
		Id:        m.ID.String(),
		Role:      string(m.Role),
		Content:   m.Content,
		CreatedAt: m.CreatedAt.Time.Format(time.RFC3339),
	}
	if m.TextID.Valid {
		proto.TextId = m.TextID.String()
	}
	return proto
}

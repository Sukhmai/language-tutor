package api

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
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
	db         *db.Queries
	jobsClient *asynq.Client
	chat       chat.ChatClient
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

	thread, err := h.resolveThread(ctx, userID, req.Msg)
	if err != nil {
		return nil, err
	}

	priorMessages, err := h.db.ListChatMessages(ctx, thread.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Persisted for conversational context only -- not analyzed, per the
	// decision that user-authored chat text isn't run through the text
	// pipeline in this version (see plan doc).
	if _, err := h.db.InsertChatMessage(ctx, db.InsertChatMessageParams{
		ThreadID: thread.ID,
		Role:     db.ChatMessageRoleUser,
		Content:  req.Msg.Content,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	history := make([]chat.Turn, len(priorMessages))
	for i, m := range priorMessages {
		history[i] = chat.Turn{Role: string(m.Role), Content: m.Content}
	}

	learningLemmas, err := h.db.GetLearningLemmas(ctx, db.GetLearningLemmasParams{
		UserID:   userID,
		Language: thread.Language,
		Limit:    targetWordCap,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	ceilingRank, err := h.db.GetKnownFrequencyCeiling(ctx, db.GetKnownFrequencyCeilingParams{
		UserID:   userID,
		Language: thread.Language,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	systemPrompt := chat.BuildSystemPrompt(thread.Language, thread.TargetLanguage, learningLemmas, ceilingRank, req.Msg.ResponseLength)

	// NOTE: this is where a future verify/rewrite pass (checking the
	// reply's actual lemma coverage against the user's known words and
	// regenerating on drift) would slot in, between Reply and persisting
	// the text row below.
	replyText, err := h.chat.Reply(ctx, systemPrompt, history, req.Msg.Content)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	textRow, err := text.SubmitAndEnqueue(ctx, h.db, h.jobsClient, db.CreateTextParams{
		UserID:         userID,
		ThreadID:       thread.ID,
		Content:        replyText,
		Language:       thread.Language,
		TargetLanguage: thread.TargetLanguage,
		Source:         "chat",
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	assistantMsg, err := h.db.InsertChatMessage(ctx, db.InsertChatMessageParams{
		ThreadID: thread.ID,
		Role:     db.ChatMessageRoleAssistant,
		Content:  replyText,
		TextID:   textRow.ID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Bumps the thread to the top of the sidebar on new activity.
	if err := h.db.TouchThread(ctx, thread.ID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&chatv1.SendMessageResponse{
		ThreadId:         thread.ID.String(),
		AssistantMessage: chatMessageToProto(assistantMsg),
	}), nil
}

func (h *ChatHandler) resolveThread(ctx context.Context, userID pgtype.UUID, req *chatv1.SendMessageRequest) (*db.Thread, error) {
	if req.ThreadId == "" {
		language := req.Language
		if language == "" {
			language = defaultLanguage
		}
		targetLanguage := req.TargetLanguage
		if targetLanguage == "" {
			targetLanguage = defaultTargetLanguage
		}
		thread, err := h.db.CreateThread(ctx, db.CreateThreadParams{
			UserID:         userID,
			Kind:           "chat",
			Language:       language,
			TargetLanguage: targetLanguage,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		return thread, nil
	}

	threadID, err := apiutil.ParseUUID(req.ThreadId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid thread_id"))
	}
	thread, err := h.db.GetThread(ctx, db.GetThreadParams{ID: threadID, UserID: userID, Kind: "chat"})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return thread, nil
}

func (h *ChatHandler) GetChatSession(ctx context.Context, req *connect.Request[chatv1.GetChatSessionRequest]) (*connect.Response[chatv1.GetChatSessionResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.ThreadId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("thread_id is required"))
	}

	threadID, err := apiutil.ParseUUID(req.Msg.ThreadId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid thread_id"))
	}

	thread, err := h.db.GetThread(ctx, db.GetThreadParams{ID: threadID, UserID: userID, Kind: "chat"})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	messages, err := h.db.ListChatMessages(ctx, thread.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	protoMessages := make([]*chatv1.ChatMessage, len(messages))
	for i, m := range messages {
		protoMessages[i] = chatMessageToProto(m)
	}

	return connect.NewResponse(&chatv1.GetChatSessionResponse{
		Id:             thread.ID.String(),
		Language:       thread.Language,
		TargetLanguage: thread.TargetLanguage,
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

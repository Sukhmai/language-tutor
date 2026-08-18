package api

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/chat"
	"github.com/sukhmai/language-tutor/internal/db"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	chatv1 "github.com/sukhmai/language-tutor/internal/gen/chat/v1"
	"github.com/sukhmai/language-tutor/internal/gen/chat/v1/chatv1connect"
	"github.com/sukhmai/language-tutor/internal/text"
)

const (
	// candidateWordCap bounds how many "learning"-status lemmas are pulled
	// from Postgres as ranking candidates -- generous on purpose, since
	// ranking (not this cap) is what determines relevance.
	candidateWordCap = 8

	// maxLearningWordsPerTurn/maxNewWordsPerTurn bound how many of those
	// ranked candidates actually reach the prompt. Kept small deliberately:
	// a short reply (a few sentences) only has room to naturally work in a
	// couple of words before the model starts forcing them in awkwardly
	// (this is what produced a nonexistent word, "almohado", in an earlier
	// generation -- see prompt.go).
	maxLearningWordsPerTurn = 2
	maxNewWordsPerTurn      = 1

	// newVocabRankWindow keeps "words to introduce" suggestions near the
	// user's level -- topically relevant but obscure (e.g. C2) vocabulary
	// isn't a good fit just because it's semantically close to the topic.
	newVocabRankWindow = 1500
)

type ChatHandler struct {
	db         *db.Queries
	jobsClient *asynq.Client
	chat       chat.ChatClient
	analyzer   text.AnalyzerClient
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

	ceilingRank, err := h.db.GetKnownFrequencyCeiling(ctx, db.GetKnownFrequencyCeilingParams{
		UserID:   userID,
		Language: thread.Language,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	learningLemmas, newVocabLemmas := h.selectTargetWords(ctx, userID, thread.Language, ceilingRank, req.Msg.Content)

	systemPrompt := chat.BuildSystemPrompt(thread.Language, thread.TargetLanguage, learningLemmas, newVocabLemmas, ceilingRank, req.Msg.ResponseLength)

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

// selectTargetWords picks which "learning" words to reinforce and which
// new-vocabulary words to optionally introduce, both ranked by topical
// relevance to the user's message via embedding similarity. If the
// analyzer/embedding call fails for any reason, this falls back to the
// old recency-based selection and skips new-vocab suggestions entirely --
// chat must never fail because embedding failed (same "non-fatal
// enrichment miss" pattern as translation, see HandleTranslate).
func (h *ChatHandler) selectTargetWords(ctx context.Context, userID pgtype.UUID, language string, ceilingRank int32, message string) (learning, newVocab []string) {
	embedding, err := h.analyzer.Embed(ctx, message, analyzerv1.EmbedMode_EMBED_MODE_QUERY)
	if err != nil {
		slog.Error("chat: embedding message failed, falling back to recency-based target words", "err", err)
		lemmas, err := h.db.GetLearningLemmas(ctx, db.GetLearningLemmasParams{
			UserID:   userID,
			Language: language,
			Limit:    candidateWordCap,
		})
		if err != nil {
			slog.Error("chat: fallback GetLearningLemmas failed", "err", err)
			return nil, nil
		}
		return capWords(lemmas, maxLearningWordsPerTurn), nil
	}
	queryVector := db.NullVector{Vector: pgvector.NewVector(embedding), Valid: true}

	lemmas, err := h.db.GetLearningLemmasByRelevance(ctx, db.GetLearningLemmasByRelevanceParams{
		UserID:    userID,
		Language:  language,
		Embedding: queryVector,
		Limit:     candidateWordCap,
	})
	if err != nil {
		slog.Error("chat: GetLearningLemmasByRelevance failed", "err", err)
	}
	learning = capWords(lemmas, maxLearningWordsPerTurn)

	if ceilingRank > 0 {
		unknown, err := h.db.GetRelevantUnknownLemmas(ctx, db.GetRelevantUnknownLemmasParams{
			Language:       language,
			CeilingRank:    ceilingRank,
			RankWindow:     newVocabRankWindow,
			UserID:         userID,
			QueryEmbedding: queryVector,
			ResultLimit:    candidateWordCap,
		})
		if err != nil {
			slog.Error("chat: GetRelevantUnknownLemmas failed", "err", err)
		}
		newVocab = capWords(unknown, maxNewWordsPerTurn)
	}

	return learning, newVocab
}

func capWords(words []string, max int) []string {
	if len(words) > max {
		return words[:max]
	}
	return words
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

package api

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	threadv1 "github.com/sukhmai/language-tutor/internal/gen/thread/v1"
)

func TestThreadShareCopiesLessonWithoutProgress(t *testing.T) {
	pool := welcomeTestPool(t)
	ctx := context.Background()
	q := db.New(pool)
	owner, err := q.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	recipient, err := q.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := q.CreateThread(ctx, db.CreateThreadParams{UserID: owner.ID, Kind: "text", Language: "es", TargetLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE threads SET title = 'A shared lesson' WHERE id = $1`, thread.ID); err != nil {
		t.Fatal(err)
	}
	text, err := q.CreateText(ctx, db.CreateTextParams{
		UserID: owner.ID, ThreadID: thread.ID, Content: "Hola.", Language: "es", TargetLanguage: "en",
		Source: "youtube", Url: pgtype.Text{String: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE texts SET analyzed_at = NOW(), translated_at = NOW() WHERE id = $1`, text.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO text_tokens (text_id, position, surface, lemma, pos, start_offset, end_offset)
		VALUES ($1, 0, 'Hola', 'hola', 'INTJ', 0, 4)`, text.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO text_sentence_translations
		(text_id, position, source_start_offset, source_end_offset, token_start, token_end, source_text, translation)
		VALUES ($1, 0, 0, 5, 0, 0, 'Hola.', 'Hello.')`, text.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO video_excerpts (text_id, token_start, token_end, has_audio, text)
		VALUES ($1, 0, 0, false, 'Hola.')`, text.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO video_practice_sets
		(user_id, text_id, language, target_language, token_start, token_end, excerpt)
		VALUES ($1, $2, 'es', 'en', 0, 0, 'Hola.')`, owner.ID, text.ID); err != nil {
		t.Fatal(err)
	}
	ownerCtx := auth.WithUserID(ctx, owner.ID.String())
	recipientCtx := auth.WithUserID(ctx, recipient.ID.String())
	h := &ThreadHandler{db: q, pool: pool}
	if _, err := h.CreateShare(recipientCtx, connect.NewRequest(&threadv1.CreateShareRequest{ThreadId: thread.ID.String()})); err == nil {
		t.Fatal("recipient created someone else's share")
	}
	created, err := h.CreateShare(ownerCtx, connect.NewRequest(&threadv1.CreateShareRequest{ThreadId: thread.ID.String()}))
	if err != nil {
		t.Fatal(err)
	}
	createdAgain, err := h.CreateShare(ownerCtx, connect.NewRequest(&threadv1.CreateShareRequest{ThreadId: thread.ID.String()}))
	if err != nil || createdAgain.Msg.ShareId != created.Msg.ShareId {
		t.Fatalf("share creation was not idempotent: %v", err)
	}
	preview, err := (&SharePreviewHandler{pool: pool}).PreviewShare(ctx, connect.NewRequest(&threadv1.PreviewShareRequest{ShareId: created.Msg.ShareId}))
	if err != nil {
		t.Fatal(err)
	}
	if preview.Msg.Title != "A shared lesson" || preview.Msg.VideoId != "dQw4w9WgXcQ" || preview.Msg.Text.GetContent() != "Hola." || preview.Msg.Text.GetId() != "share-"+created.Msg.ShareId {
		t.Fatalf("unexpected preview: %#v", preview.Msg)
	}
	timing, err := (&SharePreviewHandler{pool: pool}).GetSharePreviewTiming(ctx, connect.NewRequest(&threadv1.GetSharePreviewTimingRequest{ShareId: created.Msg.ShareId}))
	if err != nil || timing.Msg == nil {
		t.Fatalf("preview timing: %v", err)
	}
	imported, err := h.ImportShare(recipientCtx, connect.NewRequest(&threadv1.ImportShareRequest{ShareId: created.Msg.ShareId}))
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.ImportShare(recipientCtx, connect.NewRequest(&threadv1.ImportShareRequest{ShareId: created.Msg.ShareId}))
	if err != nil {
		t.Fatal(err)
	}
	if again.Msg.ThreadId != imported.Msg.ThreadId {
		t.Fatal("import was not idempotent")
	}
	var content, title string
	var tokens, sentences, excerpts, progress int
	err = pool.QueryRow(ctx, `SELECT t.content, th.title,
		(SELECT count(*) FROM text_tokens WHERE text_id = t.id),
		(SELECT count(*) FROM text_sentence_translations WHERE text_id = t.id),
		(SELECT count(*) FROM video_excerpts WHERE text_id = t.id),
		(SELECT count(*) FROM video_practice_sets WHERE text_id = t.id)
		FROM threads th JOIN texts t ON t.thread_id = th.id
		WHERE th.id = $1 AND th.user_id = $2`, imported.Msg.ThreadId, recipient.ID).
		Scan(&content, &title, &tokens, &sentences, &excerpts, &progress)
	if err != nil {
		t.Fatal(err)
	}
	if content != "Hola." || title != "A shared lesson" || tokens != 1 || sentences != 1 || excerpts != 1 || progress != 0 {
		t.Fatalf("copy = %q %q tokens=%d sentences=%d excerpts=%d progress=%d", content, title, tokens, sentences, excerpts, progress)
	}
	if _, err := h.RevokeShare(ownerCtx, connect.NewRequest(&threadv1.RevokeShareRequest{ThreadId: thread.ID.String()})); err != nil {
		t.Fatal(err)
	}
	if _, err := (&SharePreviewHandler{pool: pool}).PreviewShare(ctx, connect.NewRequest(&threadv1.PreviewShareRequest{ShareId: created.Msg.ShareId})); err == nil {
		t.Fatal("revoked share was still previewable")
	}
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM threads WHERE id = $1 AND user_id = $2`, imported.Msg.ThreadId, recipient.ID).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("revocation removed recipient's copy: %d, %v", remaining, err)
	}
}

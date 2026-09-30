package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	"github.com/sukhmai/language-tutor/internal/vocab"
)

// An adaptive set practises exactly the roster fixed at Begin: a missed word
// comes back (marked again) after the other word, and the first word to
// clear its ladder cleanly is stretched to writing a sentence.
func TestAdaptiveSetRosterLoop(t *testing.T) {
	pool := welcomeTestPool(t)
	ctx := context.Background()
	q := db.New(pool)
	user, err := q.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := q.CreateThread(ctx, db.CreateThreadParams{UserID: user.ID, Kind: "text", Language: "es", TargetLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	body := "Comemos pan fresco. Mi perro corre."
	text, err := q.CreateText(ctx, db.CreateTextParams{UserID: user.ID, ThreadID: thread.ID, Content: body, Language: "es", TargetLanguage: "en", Source: "youtube"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE texts SET analyzed_at=NOW() WHERE id=$1`, text.ID); err != nil {
		t.Fatal(err)
	}
	lexemes, err := q.UpsertLexemes(ctx, db.UpsertLexemesParams{Language: "es", Lemmas: []string{"comer", "pan", "fresco", "perro", "correr"}, Poses: []string{"VERB", "NOUN", "ADJ", "NOUN", "VERB"}})
	if err != nil {
		t.Fatal(err)
	}
	lexeme := map[string]pgtype.UUID{}
	for _, l := range lexemes {
		lexeme[l.Lemma] = l.ID
	}
	type tok struct {
		surface, lemma, pos, translation string
	}
	toks := []tok{{"Comemos", "comer", "VERB", "we eat"}, {"pan", "pan", "NOUN", "bread"}, {"fresco", "fresco", "ADJ", "fresh"}, {".", ".", "PUNCT", ""}, {"Mi", "mi", "DET", "my"}, {"perro", "perro", "NOUN", "dog"}, {"corre", "correr", "VERB", "runs"}, {".", ".", "PUNCT", ""}}
	offset := 0
	for i, tk := range toks {
		at := offset + strings.Index(body[offset:], tk.surface)
		offset = at + len(tk.surface)
		if err = q.InsertTextToken(ctx, db.InsertTextTokenParams{TextID: text.ID, Position: int32(i), Surface: tk.surface, Lemma: tk.lemma, Pos: tk.pos, Translation: tk.translation, LexemeID: lexeme[tk.lemma], StartOffset: int32(at), EndOffset: int32(offset), AltTranslations: []string{}}); err != nil {
			t.Fatal(err)
		}
	}
	if err = q.ReplaceTextSentenceTranslations(ctx, db.ReplaceTextSentenceTranslationsParams{TextID: text.ID, Sentences: []byte(`[
{"position":0,"source_start_offset":0,"source_end_offset":19,"token_start":0,"token_end":3,"source_text":"Comemos pan fresco.","translation":"We eat fresh bread."},
{"position":1,"source_start_offset":20,"source_end_offset":35,"token_start":4,"token_end":7,"source_text":"Mi perro corre.","translation":"My dog runs."}]`)}); err != nil {
		t.Fatal(err)
	}
	// perro was saved earlier (a review word); pan is the staged new word,
	// which the frontend saves just before calling BeginSet.
	for _, lemma := range []string{"perro", "pan"} {
		if _, err = vocab.EnsureSavedLexeme(ctx, q, user.ID, lexeme[lemma], pgtype.UUID{}, "en"); err != nil {
			t.Fatal(err)
		}
	}

	var setID pgtype.UUID
	if err = pool.QueryRow(ctx, `INSERT INTO video_practice_sets(user_id,text_id,language,target_language,token_start,token_end,excerpt,translation,adaptive) VALUES($1,$2,'es','en',0,7,$3,'',true) RETURNING id`, user.ID, text.ID, body).Scan(&setID); err != nil {
		t.Fatal(err)
	}
	h := &VideoPracticeHandler{pool: pool}
	set, err := loadVideoSet(ctx, pool, user.ID, setID, false)
	if err != nil {
		t.Fatal(err)
	}
	in, _, err := loadPlanInput(ctx, pool, user.ID, text.ID, setID, "es", set.excerpt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = insertAdaptiveAnchors(ctx, pool, setID, in); err != nil {
		t.Fatal(err)
	}

	actx := auth.WithUserID(ctx, uuid.UUID(user.ID.Bytes).String())
	getSet := func() *practicev1.GetSetResponse {
		t.Helper()
		res, err := h.GetSet(actx, connect.NewRequest(&practicev1.GetSetRequest{SetId: setID.String()}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg
	}

	before := getSet()
	if !before.Adaptive || before.Begun || len(before.ReviewCandidates) == 0 {
		t.Fatalf("before Begin: adaptive=%v begun=%v candidates=%d", before.Adaptive, before.Begun, len(before.ReviewCandidates))
	}
	if _, err = h.BeginSet(actx, connect.NewRequest(&practicev1.BeginSetRequest{SetId: setID.String(), NewPositions: []int32{1}, ReviewPositions: []int32{5}})); err != nil {
		t.Fatal(err)
	}
	// A second Begin changes nothing.
	if _, err = h.BeginSet(actx, connect.NewRequest(&practicev1.BeginSetRequest{SetId: setID.String(), NewPositions: []int32{0, 2}})); err != nil {
		t.Fatal(err)
	}

	lemmaAt := map[int32]string{1: "pan", 5: "perro"}
	var asked []string
	missed := false
	for range 20 {
		s := getSet()
		var next *practicev1.Item
		for _, item := range s.Items {
			if !item.Completed && item.Status == "ready" {
				next = item
				break
			}
		}
		if next == nil {
			break
		}
		var prompt map[string]any
		_ = json.Unmarshal([]byte(next.PromptJson), &prompt)
		label := next.Kind
		if word, ok := lemmaAt[next.TokenStart]; ok && next.Kind != "dictation" {
			label = fmt.Sprintf("%s:%s", word, next.Kind)
			if prompt["again"] == true {
				label += "(again)"
			}
		}
		asked = append(asked, label)

		var answer map[string]string
		if err = pool.QueryRow(ctx, `SELECT answer FROM video_practice_items WHERE id=$1`, next.Id).Scan(&answer); err != nil {
			t.Fatal(err)
		}
		reply := answer["text"] + answer["translation"]
		if next.Kind == "use" {
			reply = "Mi perro come pan."
		}
		if label == "pan:meaning" && !missed {
			reply, missed = "cheese", true
		}
		if _, err = h.SubmitAnswer(actx, connect.NewRequest(&practicev1.SubmitAnswerRequest{SetId: setID.String(), ItemId: next.Id, SubmissionId: uuid.NewString(), Answer: reply})); err != nil {
			t.Fatalf("submit %s: %v", label, err)
		}
	}

	want := "[dictation pan:meaning perro:meaning pan:meaning(again) perro:cloze pan:cloze perro:use]"
	if got := fmt.Sprint(asked); got != want {
		t.Fatalf("asked %s\nwant  %s", got, want)
	}
	after := getSet()
	if after.Status != "completed" {
		t.Fatalf("status = %s, want completed once the pending questions are omitted", after.Status)
	}
	for _, w := range after.Roster {
		if w.Status != "learned" {
			t.Fatalf("%s ended %s", w.Lemma, w.Status)
		}
	}
	if len(after.Roster) != 2 || after.Roster[0].Role != "new" || after.Roster[1].Role != "review" {
		t.Fatalf("roster = %v", after.Roster)
	}
	var retryWeight float64
	if err = pool.QueryRow(ctx, `SELECT min(e.weight) FROM evidence_events e JOIN user_words uw ON uw.id=e.user_word_id WHERE uw.lemma='pan' AND e.source='video_practice'`).Scan(&retryWeight); err != nil {
		t.Fatal(err)
	}
	if retryWeight != 0.5 {
		t.Fatalf("retry evidence weight = %v, want 0.5", retryWeight)
	}
}

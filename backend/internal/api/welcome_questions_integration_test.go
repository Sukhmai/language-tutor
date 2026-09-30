package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/practice"
	"github.com/sukhmai/language-tutor/internal/welcome"
)

// Two learners' sets copy the same validated questions from one welcome bank
// entry. The worker has no usable provider key, so a model call would fail.
func TestWelcomePracticeQuestionsShared(t *testing.T) {
	pool := welcomeTestPool(t)
	ctx := context.Background()
	lesson := installWelcomeFixture(t, pool, true)
	questions := []practice.PracticeQuestion{
		{Question: "What is said?", Options: []string{"Hello", "Goodbye", "Thanks", "Please"}, Correct: 0, Evidence: "Hola"},
		{Question: "Which greeting?", Options: []string{"Hola", "Adiós", "Gracias", "Por favor"}, Correct: 0, Evidence: "Hola"},
	}
	encoded, err := json.Marshal(questions)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO welcome_practice_questions (lesson_id,token_start,token_end,questions) VALUES ($1,0,1,$2)`, lesson.ID, encoded); err != nil {
		t.Fatal(err)
	}
	worker := practice.NewHandlers(pool, nil, nil, nil, "", "")
	for range 2 {
		user, err := db.New(pool).CreateUser(ctx)
		if err != nil {
			t.Fatal(err)
		}
		provision, err := welcome.Provision(ctx, db.New(pool), user.ID, "es", "en")
		if err != nil || provision == nil {
			t.Fatalf("provision: %v", err)
		}
		var setID pgtype.UUID
		err = pool.QueryRow(ctx, `INSERT INTO video_practice_sets (user_id,text_id,language,target_language,token_start,token_end,excerpt,translation)
VALUES ($1,$2,'es','en',0,1,'Hola.','Hello.') RETURNING id`, user.ID, provision.TextID).Scan(&setID)
		if err != nil {
			t.Fatal(err)
		}
		for position := range 2 {
			if _, err = pool.Exec(ctx, `INSERT INTO video_practice_items (set_id,position,kind,prompt,answer,status)
VALUES ($1,$2,'comprehension','{}','{}','pending')`, setID, position); err != nil {
				t.Fatal(err)
			}
		}
		payload, _ := json.Marshal(jobs.TextPayload{TextID: setID.String()})
		if err = worker.HandleGeneratePracticeQuestion(ctx, asynq.NewTask(jobs.TypeGeneratePracticeQuestion, payload)); err != nil {
			t.Fatal(err)
		}
		var ready int
		if err = pool.QueryRow(ctx, `SELECT count(*) FROM video_practice_items WHERE set_id=$1 AND kind='comprehension' AND status='ready'`, setID).Scan(&ready); err != nil || ready != 2 {
			t.Fatalf("ready questions: %d, %v", ready, err)
		}
		var firstPrompt string
		if err = pool.QueryRow(ctx, `SELECT prompt->>'instruction' FROM video_practice_items WHERE set_id=$1 AND position=0`, setID).Scan(&firstPrompt); err != nil || firstPrompt != questions[0].Question {
			t.Fatalf("first shared prompt: %q, %v", firstPrompt, err)
		}
	}
	var bankEntries int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM welcome_practice_questions WHERE lesson_id=$1`, lesson.ID).Scan(&bankEntries); err != nil || bankEntries != 1 {
		t.Fatalf("bank entries: %d, %v", bankEntries, err)
	}
}

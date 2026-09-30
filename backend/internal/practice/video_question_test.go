package practice

import "testing"

func TestValidateQuestion(t *testing.T) {
	q := PracticeQuestion{Question: "Where?", Options: []string{"At home", "Outside", "At school", "In a car"}, Correct: 0, Evidence: "en casa"}
	if err := validateQuestion(q, "Estoy en casa hoy."); err != nil {
		t.Fatal(err)
	}
	q.Evidence = "at school"
	if validateQuestion(q, "Estoy en casa hoy.") == nil {
		t.Fatal("ungrounded question accepted")
	}
	q.Evidence = "en casa"
	q.Options[1] = "At home"
	if validateQuestion(q, "Estoy en casa hoy.") == nil {
		t.Fatal("duplicate options accepted")
	}
}

func TestParseQuestions(t *testing.T) {
	excerpt := "Estoy en casa hoy. Mañana voy al parque."
	output := "```json\n" + `{"questions":[
		{"question":"¿Dónde está hoy?","options":["En casa","En el parque","En la escuela","En el coche"],"correct":0,"evidence":"en casa"},
		{"question":"¿Dónde está hoy?","options":["En casa","Fuera","En la escuela","En el coche"],"correct":0,"evidence":"en casa"},
		{"question":"¿Adónde va mañana?","options":["Al parque","A casa","Al cine","A la playa"],"correct":0,"evidence":"no está en el texto"},
		{"question":"¿Cuándo va al parque?","options":["Mañana","Hoy","Ayer","Nunca"],"correct":0,"evidence":"Mañana voy al parque"}
	]}` + "\n```"
	questions, err := parseQuestions(output, excerpt, 2)
	if err != nil {
		t.Fatal(err)
	}
	// The duplicate and the ungrounded question are dropped.
	if len(questions) != 2 || questions[1].Question != "¿Cuándo va al parque?" {
		t.Fatalf("questions = %+v", questions)
	}
	if _, err = parseQuestions(`{"questions":[]}`, excerpt, 2); err == nil {
		t.Fatal("empty response accepted")
	}
	one, err := parseQuestions(output, excerpt, 1)
	if err != nil || len(one) != 1 {
		t.Fatalf("n=1 returned %d questions, err %v", len(one), err)
	}
}

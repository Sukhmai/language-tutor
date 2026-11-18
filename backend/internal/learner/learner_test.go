package learner

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/mastery"
)

// fakeStore keeps one word's mastery rows in memory, keyed by skill.
type fakeStore struct {
	rows   map[string]*db.WordMastery
	events []db.InsertEvidenceEventParams
	cache  *db.UpdateUserWordMasteryCacheParams
}

func newFake() *fakeStore { return &fakeStore{rows: map[string]*db.WordMastery{}} }

func (f *fakeStore) GetWordMasteryForWord(context.Context, pgtype.UUID) ([]*db.WordMastery, error) {
	out := make([]*db.WordMastery, 0, len(f.rows))
	for _, r := range f.rows {
		c := *r
		out = append(out, &c)
	}
	return out, nil
}

func (f *fakeStore) GetWordMastery(_ context.Context, arg db.GetWordMasteryParams) (*db.WordMastery, error) {
	r, ok := f.rows[arg.Skill]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	c := *r
	return &c, nil
}

func (f *fakeStore) UpsertWordMasteryBase(_ context.Context, arg db.UpsertWordMasteryBaseParams) (*db.WordMastery, error) {
	if _, ok := f.rows[arg.Skill]; !ok {
		f.rows[arg.Skill] = &db.WordMastery{UserWordID: arg.UserWordID, Skill: arg.Skill, TargetForm: arg.TargetForm}
	}
	c := *f.rows[arg.Skill]
	return &c, nil
}

func (f *fakeStore) SeedSkillPriorFromComposite(_ context.Context, arg db.SeedSkillPriorFromCompositeParams) error {
	r := f.rows[arg.Skill]
	r.ProvisionalProbability = arg.ProvisionalProbability
	r.ProvisionalStrength = arg.ProvisionalStrength
	return nil
}

func (f *fakeStore) UpdateWordMastery(_ context.Context, arg db.UpdateWordMasteryParams) (*db.WordMastery, error) {
	r := f.rows[arg.Skill]
	r.VerifiedPositiveWeight = arg.VerifiedPositiveWeight
	r.VerifiedNegativeWeight = arg.VerifiedNegativeWeight
	r.MasteryProbability = arg.MasteryProbability
	return r, nil
}

func (f *fakeStore) InsertEvidenceEvent(_ context.Context, arg db.InsertEvidenceEventParams) (*db.EvidenceEvent, error) {
	f.events = append(f.events, arg)
	return &db.EvidenceEvent{}, nil
}

func (f *fakeStore) UpdateUserWordMasteryCache(_ context.Context, arg db.UpdateUserWordMasteryCacheParams) (*db.UserWord, error) {
	f.cache = &arg
	return &db.UserWord{}, nil
}

var (
	user = pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	word = pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
)

func evidence(skill string, outcome float64) Evidence {
	return Evidence{UserID: user, UserWordID: word, Skill: skill, Source: mastery.SourceVideoPractice, Outcome: outcome, Weight: 1}
}

func TestRecordFreshWord(t *testing.T) {
	f := newFake()
	res, err := Record(context.Background(), f, evidence(mastery.SkillMeaningRecognition, 1))
	if err != nil {
		t.Fatal(err)
	}
	if res.CompositeBefore != 0 || res.Composite <= 0 {
		t.Errorf("composite before=%v after=%v, want 0 → >0", res.CompositeBefore, res.Composite)
	}
	if len(f.events) != 1 || f.events[0].Source != mastery.SourceVideoPractice || string(f.events[0].Metadata) != "{}" {
		t.Errorf("event not appended as expected: %+v", f.events)
	}
	if got := f.events[0].MasteryAfter.Float64; got != res.Composite {
		t.Errorf("mastery_after=%v, want composite %v", got, res.Composite)
	}
	if f.cache == nil || f.cache.MasteryScore != res.Composite || f.cache.Status != res.Status {
		t.Errorf("cache not refreshed: %+v", f.cache)
	}
}

// A skill evidenced for the first time inherits the word's composite, so a
// second skill's first correct answer can only raise the number and a wrong
// one can only lower it -- never jump to the skill's cold-start value.
func TestRecordSeedsNewSkillFromComposite(t *testing.T) {
	f := newFake()
	f.rows[mastery.SkillMeaningRecognition] = &db.WordMastery{
		Skill: mastery.SkillMeaningRecognition, ProvisionalProbability: 0.9, ProvisionalStrength: 4,
	}
	res, err := Record(context.Background(), f, evidence(mastery.SkillCuedRecall, 1))
	if err != nil {
		t.Fatal(err)
	}
	seeded := f.rows[mastery.SkillCuedRecall]
	if math.Abs(seeded.ProvisionalProbability-res.CompositeBefore) > 1e-9 || seeded.ProvisionalStrength != mastery.NewSkillPriorStrength {
		t.Errorf("new skill prior = %v@%v, want %v@%v", seeded.ProvisionalProbability, seeded.ProvisionalStrength, res.CompositeBefore, mastery.NewSkillPriorStrength)
	}
	if res.Composite < res.CompositeBefore {
		t.Errorf("correct answer lowered composite %v → %v", res.CompositeBefore, res.Composite)
	}

	f2 := newFake()
	f2.rows[mastery.SkillMeaningRecognition] = &db.WordMastery{
		Skill: mastery.SkillMeaningRecognition, ProvisionalProbability: 0.9, ProvisionalStrength: 4,
	}
	res, err = Record(context.Background(), f2, evidence(mastery.SkillCuedRecall, 0))
	if err != nil {
		t.Fatal(err)
	}
	if res.Composite > res.CompositeBefore {
		t.Errorf("wrong answer raised composite %v → %v", res.CompositeBefore, res.Composite)
	}
}

func TestRecordRejectsInvalidEvidence(t *testing.T) {
	cases := map[string]func(*Evidence){
		"no source":     func(e *Evidence) { e.Source = "" },
		"unknown skill": func(e *Evidence) { e.Skill = "vibes" },
		"outcome > 1":   func(e *Evidence) { e.Outcome = 1.5 },
		"outcome NaN":   func(e *Evidence) { e.Outcome = math.NaN() },
		"zero weight":   func(e *Evidence) { e.Weight = 0 },
		"no word":       func(e *Evidence) { e.UserWordID = pgtype.UUID{} },
	}
	for name, mutate := range cases {
		ev := evidence(mastery.SkillMeaningRecognition, 1)
		mutate(&ev)
		f := newFake()
		if _, err := Record(context.Background(), f, ev); !errors.Is(err, ErrInvalidEvidence) {
			t.Errorf("%s: err = %v, want ErrInvalidEvidence", name, err)
		}
		if len(f.events) != 0 {
			t.Errorf("%s: wrote an event despite invalid input", name)
		}
	}
}

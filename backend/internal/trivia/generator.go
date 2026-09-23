package trivia

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
)

const PromptVersion = "trivia-generate-v1"
const CriticVersion = "trivia-critic-v1"

type Target struct {
	LexemeID, Lemma, POS, Gloss, Band string
	FrequencyRank                     int32
}
type Generated struct {
	Target   Target
	Question Question
}
type Critique struct {
	Index       int    `json:"index"`
	Accepted    bool   `json:"accepted"`
	FailureCode string `json:"failure_code"`
}

type GenerationModel interface {
	Generate(context.Context, []Target) ([]Question, error)
	Critique(context.Context, []Generated) ([]Critique, error)
	Version() string
}

type anthropicGenerationModel struct {
	client anthropic.Client
	model  anthropic.Model
}

func NewAnthropicGenerationModel(apiKey, model string) GenerationModel {
	return &anthropicGenerationModel{client: anthropic.NewClient(option.WithAPIKey(apiKey), option.WithMaxRetries(3)), model: anthropic.Model(model)}
}
func (m *anthropicGenerationModel) Version() string { return string(m.model) }

const generationPrompt = `Create one Spanish vocabulary quizbowl question for each target. Input contains only lemma, POS, canonical English gloss, and difficulty band. Return a JSON array in input order. Each object must contain answer_es, answer_en, aliases (Spanish only), exactly four Spanish clue sentences ordered indirect-to-concrete, explanation, example_es, example_en, and usage_note. Targets are content lexemes, not general-knowledge entities. Never include the answer, any inflection of it, or its English gloss in a clue. Clues should cover meaning, polysemy, collocation, or real-world use; the example must be natural and contain the target lemma or an inflection. No markdown.`
const criticPrompt = `Act as an independent Spanish vocabulary editor. Review each proposed question for ambiguity, unnatural or false usage, indirect-to-concrete clue ordering, answer or translation leakage, disconnected example, and inappropriate difficulty. Return only a JSON array with one object per input: {"index":0,"accepted":true,"failure_code":""}. For rejection use exactly one bounded code: ambiguous, unnatural, false_usage, poor_order, giveaway, disconnected_example, wrong_difficulty, or malformed.`

func (m *anthropicGenerationModel) call(ctx context.Context, system string, input any, out any) error {
	b, _ := json.Marshal(input)
	resp, err := m.client.Messages.New(ctx, anthropic.MessageNewParams{Model: m.model, MaxTokens: 5000, System: []anthropic.TextBlockParam{{Text: system}}, Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(string(b)))}})
	if err != nil {
		return err
	}
	var body strings.Builder
	for _, block := range resp.Content {
		if t := block.AsText(); t.Text != "" {
			body.WriteString(t.Text)
		}
	}
	raw := strings.TrimSpace(body.String())
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimSuffix(raw, "```")
	return json.Unmarshal([]byte(strings.TrimSpace(raw)), out)
}
func (m *anthropicGenerationModel) Generate(ctx context.Context, targets []Target) ([]Question, error) {
	safe := make([]map[string]string, len(targets))
	for i, t := range targets {
		safe[i] = map[string]string{"lemma": t.Lemma, "pos": t.POS, "gloss": t.Gloss, "difficulty": t.Band}
	}
	var out []Question
	if err := m.call(ctx, generationPrompt, safe, &out); err != nil {
		return nil, err
	}
	return out, nil
}
func (m *anthropicGenerationModel) Critique(ctx context.Context, items []Generated) ([]Critique, error) {
	var out []Critique
	if err := m.call(ctx, criticPrompt, items, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type Analyzer interface {
	Analyze(context.Context, string, string) (*analyzerv1.AnalyzeResponse, error)
}
type Validator struct{ Analyzer Analyzer }

func (v Validator) Validate(ctx context.Context, g Generated) error {
	q := g.Question
	if len(q.Clues) != 4 || q.AnswerES == "" || q.AnswerEN == "" || q.Explanation == "" || q.ExampleES == "" || q.ExampleEN == "" || q.UsageNote == "" {
		return errors.New("malformed")
	}
	if NormalizeAnswer(q.AnswerES) != NormalizeAnswer(g.Target.Lemma) {
		return errors.New("noncanonical_answer")
	}
	for _, clue := range q.Clues {
		n := len(strings.Fields(clue))
		if n < 4 || n > 45 || !SpanishOnly(clue) || ContainsAnswer(clue, g.Target.Lemma, q.Aliases) || strings.Contains(" "+NormalizeAnswer(clue)+" ", " "+NormalizeAnswer(g.Target.Gloss)+" ") {
			return errors.New("clue_invalid")
		}
		if v.Analyzer != nil {
			a, err := v.Analyzer.Analyze(ctx, clue, "es")
			if err != nil {
				return err
			}
			for _, tok := range a.Tokens {
				if NormalizeAnswer(tok.Lemma) == NormalizeAnswer(g.Target.Lemma) {
					return errors.New("inflection_leak")
				}
			}
		}
	}
	if v.Analyzer != nil {
		a, err := v.Analyzer.Analyze(ctx, q.ExampleES, "es")
		if err != nil {
			return err
		}
		found := false
		for _, tok := range a.Tokens {
			if NormalizeAnswer(tok.Lemma) == NormalizeAnswer(g.Target.Lemma) {
				found = true
				break
			}
		}
		if !found {
			return errors.New("example_missing_target")
		}
	}
	return nil
}

// SpanishOnly is a deliberately conservative deterministic language gate.
// The structured critic remains responsible for fluency; this catches an
// accidentally English sentence before any content can become playable.
func SpanishOnly(value string) bool {
	spanish := map[string]bool{"el": true, "la": true, "los": true, "las": true, "un": true, "una": true, "de": true, "del": true, "que": true, "se": true, "es": true, "en": true, "con": true, "por": true, "para": true, "puede": true, "como": true, "algo": true, "suele": true, "describe": true, "indica": true, "menudo": true, "implica": true}
	english := map[string]bool{"the": true, "a": true, "an": true, "is": true, "are": true, "to": true, "of": true, "in": true, "with": true, "for": true, "this": true, "that": true, "can": true, "often": true, "means": true, "describes": true}
	foundSpanish := false
	for _, word := range strings.Fields(NormalizeAnswer(value)) {
		if english[word] {
			return false
		}
		if spanish[word] {
			foundSpanish = true
		}
	}
	return foundSpanish
}

func ContentHash(q Question) string {
	copy := q
	copy.ID = ""
	b, _ := json.Marshal(copy)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func ApplyGeneratedMetadata(g *Generated, index int) {
	g.Question.ID = fmt.Sprintf("generated-%s-%d", ContentHash(g.Question)[:16], index)
	g.Question.Lemma = g.Target.Lemma
	g.Question.POS = g.Target.POS
	g.Question.Band = g.Target.Band
	g.Question.AnswerES = g.Target.Lemma
	g.Question.AnswerEN = g.Target.Gloss
}

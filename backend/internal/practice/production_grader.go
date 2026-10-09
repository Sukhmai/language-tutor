package practice

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

const productionPromptVersion = "production-grade-v2"

type GradeInput struct {
	Language           string
	FeedbackLanguage   string
	TargetLemma        string
	TargetTranslation  string
	SourceSentence     string
	Answer             string
	AnalyzerFoundLemma bool
	AnalyzerLemmas     []string
}

type ProductionGrade struct {
	TargetUse       string `json:"target_use"`
	TaskFulfilled   bool   `json:"task_fulfilled"`
	DetailSuccess   bool   `json:"detail_success"`
	AmbitionSuccess bool   `json:"ambition_success"`
	Feedback        string `json:"feedback"`
	Correction      string `json:"correction"`
	Evidence        string `json:"evidence"`
	Model           string `json:"-"`
}

type ProductionGrader interface {
	Grade(ctx context.Context, input GradeInput) (ProductionGrade, error)
}

type anthropicProductionGrader struct {
	client anthropic.Client
	model  anthropic.Model
}

func NewAnthropicProductionGrader(apiKey, model string) ProductionGrader {
	return &anthropicProductionGrader{
		client: anthropic.NewClient(option.WithAPIKey(apiKey), option.WithMaxRetries(2)),
		model:  anthropic.Model(model),
	}
}

const productionGraderSystemPrompt = `You grade one short sentence written by a language learner. The target language is %s. Write feedback in %s.

Evaluate these dimensions independently:
- target_use: "correct" when the target lemma is used naturally with the requested meaning and an acceptable form/construction; "partial" when the intended use is clear and comprehensible but its inflection, required preposition, agreement, or collocation needs correction; "incorrect" when it is absent, has the wrong meaning, is meaningless, or merely copies the source sentence.
- task_fulfilled: true only for an original, comprehensible communicative sentence that makes the target meaning clear. A fragment such as "Yo aprovecho" is not enough.
- detail_success: true when the sentence meaningfully says when, where, why, how, what, or with whom. Length alone does not count.
- ambition_success: true only when the learner successfully uses a meaningful additional clause, connector, or challenging tense/mood. Do not reward verbosity, and do not award this for a substantially incorrect attempted structure.

The analyzer signal is evidence, not an absolute verdict: it can miss unusual but valid forms. Compare against the source sentence only to detect copying; do not require the learner to reproduce it.

Return exactly one JSON object with these keys:
{"target_use":"correct|partial|incorrect","task_fulfilled":true,"detail_success":true,"ambition_success":false,"feedback":"one concise encouraging sentence","correction":"the learner's sentence rewritten correctly in the target language","evidence":"one short reason grounded in the learner's words"}
The correction field must always show what the sentence SHOULD BE: whenever target_use is "partial" or "incorrect", or the sentence has any error in grammar, agreement, spelling, accents, word choice or naturalness, give the full corrected sentence, changing only what is wrong and keeping the learner's meaning. Leave it empty only when the sentence is already fully correct. Never describe the fix without also giving the corrected sentence, and never put the corrected sentence only in the feedback text.
Do not include markdown or additional keys.`

func (g *anthropicProductionGrader) Grade(ctx context.Context, input GradeInput) (ProductionGrade, error) {
	payload, err := json.Marshal(map[string]any{
		"target_lemma":         input.TargetLemma,
		"target_meaning":       input.TargetTranslation,
		"source_sentence":      input.SourceSentence,
		"learner_sentence":     input.Answer,
		"analyzer_found_lemma": input.AnalyzerFoundLemma,
		"analyzer_lemmas":      input.AnalyzerLemmas,
	})
	if err != nil {
		return ProductionGrade{}, fmt.Errorf("production grader: marshal input: %w", err)
	}
	feedbackLanguage := input.FeedbackLanguage
	if feedbackLanguage == "" {
		feedbackLanguage = "en"
	}
	resp, err := g.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:       g.model,
		MaxTokens:   500,
		Temperature: anthropic.Float(0),
		System: []anthropic.TextBlockParam{{Text: fmt.Sprintf(
			productionGraderSystemPrompt, input.Language, feedbackLanguage,
		)}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(string(payload))),
		},
	})
	if err != nil {
		return ProductionGrade{}, fmt.Errorf("production grader: anthropic messages.new: %w", err)
	}
	var output strings.Builder
	for _, block := range resp.Content {
		if text := block.AsText(); text.Text != "" {
			output.WriteString(text.Text)
		}
	}
	var grade ProductionGrade
	if err := json.Unmarshal([]byte(stripJSONFence(output.String())), &grade); err != nil {
		return ProductionGrade{}, fmt.Errorf("production grader: unmarshal response: %w", err)
	}
	if err := validateProductionGrade(grade); err != nil {
		return ProductionGrade{}, err
	}
	grade.Model = string(g.model)
	return grade, nil
}

func validateProductionGrade(grade ProductionGrade) error {
	if grade.TargetUse != "correct" && grade.TargetUse != "partial" && grade.TargetUse != "incorrect" {
		return fmt.Errorf("production grader: invalid target_use %q", grade.TargetUse)
	}
	if strings.TrimSpace(grade.Feedback) == "" || strings.TrimSpace(grade.Evidence) == "" {
		return fmt.Errorf("production grader: feedback and evidence are required")
	}
	return nil
}

func stripJSONFence(value string) string {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "```") {
		return value
	}
	value = strings.TrimPrefix(value, "```")
	if newline := strings.IndexByte(value, '\n'); newline >= 0 {
		value = value[newline+1:]
	}
	value = strings.TrimSuffix(strings.TrimSpace(value), "```")
	return strings.TrimSpace(value)
}

// Package comprehension owns the narrow LLM boundary for material-based
// comprehension practice. It deliberately has no HTTP/API knowledge: the
// worker supplies durable source/attempt data and persists the result.
package comprehension

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

const promptVersion = "comprehension-v1"

type GeneratedQuestion struct {
	Prompt          string `json:"prompt"`
	ReferenceAnswer string `json:"reference_answer"`
	Rubric          string `json:"rubric"`
	Evidence        string `json:"evidence"`
}

type AnswerForGrading struct {
	QuestionID      string `json:"question_id"`
	Prompt          string `json:"prompt"`
	ReferenceAnswer string `json:"reference_answer"`
	Rubric          string `json:"rubric"`
	Evidence        string `json:"evidence"`
	Answer          string `json:"answer"`
}

type GeneratedGrade struct {
	QuestionID string `json:"question_id"`
	Score      int32  `json:"score"`
	Feedback   string `json:"feedback"`
	Correction string `json:"correction"`
	Evidence   string `json:"evidence"`
}

type Client interface {
	Generate(ctx context.Context, source, language, targetLanguage string, questionCount int32) ([]GeneratedQuestion, error)
	Grade(ctx context.Context, source, language, targetLanguage string, answers []AnswerForGrading) ([]GeneratedGrade, error)
}

type anthropicClient struct {
	client anthropic.Client
	model  anthropic.Model
}

func NewAnthropicClient(apiKey, model string) Client {
	return &anthropicClient{client: anthropic.NewClient(option.WithAPIKey(apiKey)), model: anthropic.Model(model)}
}

func (c *anthropicClient) Generate(ctx context.Context, source, language, targetLanguage string, questionCount int32) ([]GeneratedQuestion, error) {
	system := fmt.Sprintf(`You create factual reading-comprehension practice for a learner of %s.
Write exactly %d open-ended questions in %s based only on the supplied material. The learner should be able to answer in %s or %s. Do not ask about grammar. Each question needs a concise reference answer, a factual rubric, and a short exact evidence excerpt from the source.
Return only valid JSON: {"questions":[{"prompt":"...","reference_answer":"...","rubric":"...","evidence":"..."}]}.`, language, questionCount, language, language, targetLanguage)
	var result struct {
		Questions []GeneratedQuestion `json:"questions"`
	}
	if err := c.requestJSON(ctx, system, boundedSource(source), &result); err != nil {
		return nil, err
	}
	if len(result.Questions) != int(questionCount) {
		return nil, fmt.Errorf("generation returned %d questions, want %d", len(result.Questions), questionCount)
	}
	for i, q := range result.Questions {
		if strings.TrimSpace(q.Prompt) == "" || strings.TrimSpace(q.ReferenceAnswer) == "" || strings.TrimSpace(q.Rubric) == "" || strings.TrimSpace(q.Evidence) == "" {
			return nil, fmt.Errorf("generation question %d has a missing required field", i+1)
		}
	}
	return result.Questions, nil
}

func (c *anthropicClient) Grade(ctx context.Context, source, language, targetLanguage string, answers []AnswerForGrading) ([]GeneratedGrade, error) {
	encoded, err := json.Marshal(answers)
	if err != nil {
		return nil, fmt.Errorf("marshal grading inputs: %w", err)
	}
	system := fmt.Sprintf(`You grade factual reading comprehension of %s material. Grade semantic understanding, not grammar or spelling. A learner may answer in %s or %s. For every supplied answer, assign an integer score from 0 to 3, give concise feedback in %s, state a correction/model answer, and include a short evidence excerpt from the source.
Return only valid JSON: {"grades":[{"question_id":"...","score":0,"feedback":"...","correction":"...","evidence":"..."}]}. Return one grade for every input question_id.`, language, language, targetLanguage, targetLanguage)
	user := fmt.Sprintf("SOURCE:\n%s\n\nANSWERS TO GRADE:\n%s", boundedSource(source), string(encoded))
	var result struct {
		Grades []GeneratedGrade `json:"grades"`
	}
	if err := c.requestJSON(ctx, system, user, &result); err != nil {
		return nil, err
	}
	if len(result.Grades) != len(answers) {
		return nil, fmt.Errorf("grading returned %d grades, want %d", len(result.Grades), len(answers))
	}
	seen := make(map[string]bool, len(result.Grades))
	for _, grade := range result.Grades {
		if grade.QuestionID == "" || grade.Score < 0 || grade.Score > 3 || strings.TrimSpace(grade.Feedback) == "" || strings.TrimSpace(grade.Correction) == "" || strings.TrimSpace(grade.Evidence) == "" || seen[grade.QuestionID] {
			return nil, fmt.Errorf("grading returned an invalid grade")
		}
		seen[grade.QuestionID] = true
	}
	return result.Grades, nil
}

func (c *anthropicClient) requestJSON(ctx context.Context, system, user string, out any) error {
	resp, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: 2048,
		System:    []anthropic.TextBlockParam{{Text: system}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(user))},
	})
	if err != nil {
		return fmt.Errorf("anthropic messages.new: %w", err)
	}
	var raw strings.Builder
	for _, block := range resp.Content {
		if text := block.AsText(); text.Text != "" {
			raw.WriteString(text.Text)
		}
	}
	jsonText := strings.TrimSpace(raw.String())
	jsonText = strings.TrimPrefix(jsonText, "```json")
	jsonText = strings.TrimPrefix(jsonText, "```")
	jsonText = strings.TrimSuffix(strings.TrimSpace(jsonText), "```")
	if err := json.Unmarshal([]byte(strings.TrimSpace(jsonText)), out); err != nil {
		return fmt.Errorf("decode provider JSON: %w", err)
	}
	return nil
}

// Keep one runaway transcript from consuming an unbounded request. The text
// remains the database source of truth; this is only an LLM context limit.
func boundedSource(source string) string {
	const maxRunes = 30000
	if utf8.RuneCountInString(source) <= maxRunes {
		return source
	}
	return string([]rune(source)[:maxRunes])
}

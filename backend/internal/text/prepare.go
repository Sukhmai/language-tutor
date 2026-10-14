package text

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

// PrepareVideo retains the reviewed transcript while obtaining real audio word
// timings. Unlike ordinary submissions it must not silently fall back to captions.
func (h *Handlers) PrepareVideo(ctx context.Context, id pgtype.UUID, reviewed string) error {
	offline := *h
	offline.preparing = true
	offline.analytics = nil
	row, err := offline.queries.GetTextByID(ctx, id)
	if err != nil {
		return err
	}
	videoID, err := youtube.ExtractVideoID(row.Url.String)
	if err != nil {
		return err
	}
	if err := offline.fetchDiarizedTranscript(ctx, id, row, videoID); err != nil {
		return err
	}
	if err := offline.queries.UpdateTextContent(ctx, db.UpdateTextContentParams{ID: id, Content: reviewed}); err != nil {
		return err
	}
	if err := offline.queries.MarkTextTranscriptFormatted(ctx, id); err != nil {
		return err
	}
	return offline.Prepare(ctx, id.String())
}

// Prepare runs the existing stages synchronously for an operator-owned draft.
// No queue or product analytics: preparing a template is not learner activity.
func (h *Handlers) Prepare(ctx context.Context, textID string) error {
	offline := *h
	offline.preparing = true
	offline.analytics = nil
	payload, err := json.Marshal(jobs.TextPayload{TextID: textID})
	if err != nil {
		return err
	}
	task := asynq.NewTask(jobs.TypeAnalyzeText, payload)
	if err := offline.HandleAnalyze(ctx, task); err != nil {
		return err
	}
	if err := offline.HandleTranslate(ctx, task); err != nil {
		return err
	}
	return offline.HandleAlignTextAudio(ctx, task)
}

// PrepareTranslation re-runs only the translate stage for an operator-owned
// draft, so a gloss variant of an already prepared lesson can be derived
// without repeating transcription or audio alignment.
func (h *Handlers) PrepareTranslation(ctx context.Context, textID string) error {
	offline := *h
	offline.preparing = true
	offline.analytics = nil
	payload, err := json.Marshal(jobs.TextPayload{TextID: textID})
	if err != nil {
		return err
	}
	return offline.HandleTranslate(ctx, asynq.NewTask(jobs.TypeTranslateText, payload))
}

// PrepareDictionaryGlosses applies the analyze stage's instant dictionary fill
// to a draft's existing tokens in place: the primary sense as the gloss, the
// rest as alternates, and a canonical sense id only for one-sense lemmas.
// HandleAnalyze does the same while inserting tokens, but re-running it would
// replace them and orphan their audio timings, so a cloned lesson that is being
// re-glossed uses this instead. Run it before PrepareTranslation, which then
// only has to resolve the tokens the dictionary leaves open.
func (h *Handlers) PrepareDictionaryGlosses(ctx context.Context, textID string) error {
	var id pgtype.UUID
	if err := id.Scan(textID); err != nil {
		return err
	}
	row, err := h.queries.GetTextByID(ctx, id)
	if err != nil {
		return err
	}
	tokens, err := h.queries.GetTextTokens(ctx, id)
	if err != nil {
		return err
	}
	analyzerTokens := make([]*analyzerv1.AnalyzerToken, len(tokens))
	for i, tok := range tokens {
		analyzerTokens[i] = &analyzerv1.AnalyzerToken{Surface: tok.Surface, Lemma: tok.Lemma, Pos: tok.Pos}
	}
	senses, err := h.lookupSenses(ctx, row.Language, row.TargetLanguage, analyzerTokens)
	if err != nil {
		return err
	}
	for _, tok := range tokens {
		translation := loadingPlaceholder
		alternates := []string{}
		var senseID pgtype.UUID
		if !needsTranslation(tok.Pos) {
			translation = ""
		} else if group, ok := senses.lookup(strings.ToLower(tok.Lemma), tok.Pos); ok {
			if offered, ids := group.offered(); len(offered) > 0 {
				translation = offered[0]
				if len(offered) == 1 {
					senseID = ids[0]
				} else {
					alternates = offered[1:]
				}
			}
		}
		if err := h.queries.SetTextTokenDictionaryGloss(ctx, db.SetTextTokenDictionaryGlossParams{
			TextID: id, Position: tok.Position, Translation: translation,
			AltTranslations: alternates, LexemeSenseID: senseID,
		}); err != nil {
			return err
		}
	}
	return nil
}

package text

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/db"
)

// RealignAudio re-runs token-to-audio alignment for one text with the current
// aligner, replacing its stored timings. It needs only the database, so
// operator scripts can repair texts aligned by an older aligner without
// building the full worker handlers.
func RealignAudio(ctx context.Context, pool *pgxpool.Pool, id pgtype.UUID) error {
	h := &Handlers{pool: pool, queries: db.New(pool)}
	return h.alignTextAudio(ctx, id)
}

// maxRunTokens bounds how many consecutive tokens may share one transcript
// word: tokenizers split contractions into 2 pieces (We|'ve, do|n't) and, for
// forms like "gonna"/"wanna", more rarely 3.
const maxRunTokens = 3

// alignTranscriptWords is intentionally conservative: it only emits an
// alignment for matching lexical tokens. Punctuation has no acoustic span and
// unmatched words fall back to a containing transcript turn in a later UI.
//
// A token normally matches one transcript word. Tokenizers split what ASR
// returns as a single word (We've -> We + 've, gonna -> gon + na), so when no
// word equals the token, a short run of consecutive tokens whose joined text
// equals one word shares that word's span, split by character length.
func alignTranscriptWords(tokens []*db.TextToken, words []*db.AudioTranscriptWord) []tokenAudioTiming {
	words = repairCollapsedWords(words)
	type lexical struct {
		token  *db.TextToken
		needle string
	}
	var lex []lexical
	for _, token := range tokens {
		if needle := normalizedSpoken(token.Surface); needle != "" {
			lex = append(lex, lexical{token, needle})
		}
	}
	result := make([]tokenAudioTiming, 0, len(lex))
	wordIndex := 0
	for k := 0; k < len(lex); {
		match, run := -1, 0
		for i := wordIndex; i < len(words) && i < wordIndex+8 && run == 0; i++ {
			spoken := normalizedSpoken(words[i].Surface)
			if spoken == lex[k].needle {
				match, run = i, 1
				break
			}
			if !strings.HasPrefix(spoken, lex[k].needle) {
				continue
			}
			joined := lex[k].needle
			for n := 2; n <= maxRunTokens && k+n <= len(lex) && len(joined) < len(spoken); n++ {
				joined += lex[k+n-1].needle
				if joined == spoken {
					match, run = i, n
					break
				}
			}
		}
		if match < 0 {
			k++
			continue
		}
		word := words[match]
		total := 0
		for _, piece := range lex[k : k+run] {
			total += utf8.RuneCountInString(piece.needle)
		}
		span := word.EndMillis - word.StartMillis
		done := 0
		for _, piece := range lex[k : k+run] {
			start := word.StartMillis + int32(int64(span)*int64(done)/int64(total))
			done += utf8.RuneCountInString(piece.needle)
			end := word.StartMillis + int32(int64(span)*int64(done)/int64(total))
			result = append(result, tokenAudioTiming{
				TokenID: piece.token.ID, StartMillis: start, EndMillis: end, Confidence: word.Confidence,
			})
		}
		wordIndex = match + 1
		k += run
	}
	return result
}

// Thresholds for repairCollapsedWords. No spoken word lasts 30ms; the ASR emits
// such spans as placeholders when it cannot place words in fast, run-together
// speech, packing a run of them back to back and leaving the real time as a
// hole before the next word. A repair is only trusted when the hole works out
// to a believable per-word duration.
const (
	collapsedWordMaxMillis = 30
	collapsedRunMinWords   = 3
	repairMinPerWordMillis = 100
	repairMaxPerWordMillis = 600
)

// repairCollapsedWords re-times runs of placeholder-length ASR words. Each run
// is spread across the window between the previous word's end and the next
// word's start, weighted by letter count (a cheap stand-in for duration, so
// "a" gets less time than "parecido"). Runs at the edge of the track, or whose
// window implies an implausible pace, are left as returned. The input is not
// modified.
func repairCollapsedWords(words []*db.AudioTranscriptWord) []*db.AudioTranscriptWord {
	collapsed := func(w *db.AudioTranscriptWord) bool {
		return w.EndMillis-w.StartMillis <= collapsedWordMaxMillis
	}
	var out []*db.AudioTranscriptWord
	for i := 0; i < len(words); {
		if !collapsed(words[i]) {
			i++
			continue
		}
		j := i
		for j < len(words) && collapsed(words[j]) {
			j++
		}
		n := int32(j - i)
		if n >= collapsedRunMinWords && i > 0 && j < len(words) {
			from, to := words[i-1].EndMillis, words[j].StartMillis
			if per := (to - from) / n; per >= repairMinPerWordMillis && per <= repairMaxPerWordMillis {
				if out == nil {
					out = make([]*db.AudioTranscriptWord, len(words))
					copy(out, words)
				}
				weights := make([]int, n)
				total := 0
				for k := range weights {
					weights[k] = max(utf8.RuneCountInString(normalizedSpoken(words[i+k].Surface)), 1)
					total += weights[k]
				}
				done := 0
				for k := range weights {
					fixed := *words[i+k]
					fixed.StartMillis = from + int32(int64(to-from)*int64(done)/int64(total))
					done += weights[k]
					fixed.EndMillis = from + int32(int64(to-from)*int64(done)/int64(total))
					out[i+k] = &fixed
				}
			}
		}
		i = j
	}
	if out == nil {
		return words
	}
	return out
}

type tokenAudioTiming struct {
	TokenID     pgtype.UUID
	StartMillis int32
	EndMillis   int32
	Confidence  float64
}

func normalizedSpoken(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if r == '\u2019' { // ASR often returns a typographic apostrophe
			r = '\''
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '\'' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

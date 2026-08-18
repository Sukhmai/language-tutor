package chat

import (
	"fmt"
	"strings"
)

// newUserBaselineRank is the frequency-rank ceiling assumed for a user with
// no words at status "known" yet (brand new, or none of their known lemmas
// have a ranked frequency entry). Chosen as a rough functional-beginner
// core vocabulary size; not tuned against real usage yet.
const newUserBaselineRank = 2000

// defaultResponseLengthSentences is used when the caller doesn't specify a
// target (e.g. a request field of 0), matching the previous hardcoded
// "2-4 sentences" behavior.
const defaultResponseLengthSentences = 3

// BuildSystemPrompt builds the chat system prompt from data already in the
// schema (learning-status lemmas + a known-vocabulary frequency ceiling)
// rather than a CEFR/level label -- level labels were found to lose their
// effect over a multi-turn conversation ("alignment drift"); a concrete
// frequency-rank ceiling plus explicit target words is the steadier signal.
// responseLengthSentences follows the same principle: a concrete sentence
// count instead of a vague length descriptor.
//
// This returns a single string so a future verify/rewrite pass (checking
// the reply's actual lemma coverage and regenerating on drift) can wrap
// ChatClient.Reply's output without changing prompt construction at all.
func BuildSystemPrompt(language, targetLanguage string, targetWords, newVocabWords []string, ceilingRank int32, responseLengthSentences int32) string {
	if ceilingRank <= 0 {
		ceilingRank = newUserBaselineRank
	}
	if responseLengthSentences <= 0 {
		responseLengthSentences = defaultResponseLengthSentences
	}

	var b strings.Builder
	fmt.Fprintf(&b, "You are a conversational partner helping a learner practice %s. ", language)
	fmt.Fprintf(&b, "Reply naturally in %s only -- never switch to %s. ", language, targetLanguage)
	fmt.Fprintf(&b, "Keep replies to about %d sentences and favor common, everyday vocabulary: roughly the %d most frequent words of the language, not rare or literary terms. ", responseLengthSentences, ceilingRank)

	if len(targetWords) > 0 {
		fmt.Fprintf(&b, "Where it fits naturally, try to use these words: %s. Don't force them if they don't fit, and don't call attention to them. ", strings.Join(targetWords, ", "))
	}

	if len(newVocabWords) > 0 {
		fmt.Fprintf(&b, "The learner doesn't know these words yet, but they're relevant here: %s. You may introduce at most one of them, only if it fits naturally, and only in a sentence where context makes its meaning inferable. Skip them entirely rather than force one in. ", strings.Join(newVocabWords, ", "))
	}

	b.WriteString("Respond as a natural conversational turn -- don't explain word choices or describe what you're doing.")

	return b.String()
}

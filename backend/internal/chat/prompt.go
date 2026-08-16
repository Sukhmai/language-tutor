package chat

import (
	"fmt"
	"strings"
)

// newUserBaselineRank is the frequency-rank ceiling assumed for a user with
// no words at status "known" yet (brand new, or none of their known lemmas
// have a ranked frequency entry). Chosen as a rough functional-beginner
// core vocabulary size; not tuned against real usage yet.
const newUserBaselineRank = 500

// BuildSystemPrompt builds the chat system prompt from data already in the
// schema (learning-status lemmas + a known-vocabulary frequency ceiling)
// rather than a CEFR/level label -- level labels were found to lose their
// effect over a multi-turn conversation ("alignment drift"); a concrete
// frequency-rank ceiling plus explicit target words is the steadier signal.
//
// This returns a single string so a future verify/rewrite pass (checking
// the reply's actual lemma coverage and regenerating on drift) can wrap
// ChatClient.Reply's output without changing prompt construction at all.
func BuildSystemPrompt(language, targetLanguage string, targetWords []string, ceilingRank int32) string {
	if ceilingRank <= 0 {
		ceilingRank = newUserBaselineRank
	}

	var b strings.Builder
	fmt.Fprintf(&b, "You are a conversational partner helping a learner practice %s. ", language)
	fmt.Fprintf(&b, "Reply naturally in %s only -- never switch to %s. ", language, targetLanguage)
	fmt.Fprintf(&b, "Keep replies short (2-4 sentences) and favor common, everyday vocabulary: roughly the %d most frequent words of the language, not rare or literary terms. ", ceilingRank)

	if len(targetWords) > 0 {
		fmt.Fprintf(&b, "Where it fits naturally, try to use these words: %s. Don't force them if they don't fit, and don't call attention to them. ", strings.Join(targetWords, ", "))
	}

	b.WriteString("Respond as a natural conversational turn -- don't explain word choices or describe what you're doing.")

	return b.String()
}

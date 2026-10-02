package vocab

// CEFRMarker is one proficiency-level milestone plotted on the vocabulary
// progress dashboard, expressed as a vocabulary-size threshold (standard
// reference figures for functional-to-fluent Spanish reading vocabulary,
// capped by ProbeMaxRank -- the product-level ceiling shared by every
// language's eligible probe lexicon).
type CEFRMarker struct {
	Level     string
	WordCount int32
}

// cefrMarkersByLanguage holds the marker sets seen so far. Language is a
// parameter (per the language-agnostic architecture direction in CLAUDE.md)
// so another language's markers slot in here without touching any caller.
var cefrMarkersByLanguage = map[string][]CEFRMarker{
	"es": {
		{Level: "A1", WordCount: 500},
		{Level: "A2", WordCount: 1000},
		{Level: "B1", WordCount: 2000},
		{Level: "B2", WordCount: 4000},
		{Level: "C1", WordCount: 8000},
		{Level: "C2", WordCount: 16000},
	},
	// English thresholds are lower at the top than Spanish: English reading
	// vocabulary references plateau earlier, and the eligible English probe
	// lexicon (dictionary-validated lemmas) is ~8.7k, so a marker past that
	// could never be reached by a measured ability. Revisit if the English
	// sense coverage grows.
	"en": {
		{Level: "A1", WordCount: 1000},
		{Level: "A2", WordCount: 2000},
		{Level: "B1", WordCount: 3000},
		{Level: "B2", WordCount: 4500},
		{Level: "C1", WordCount: 6500},
		{Level: "C2", WordCount: 8500},
	},
}

// CEFRMarkers returns the proficiency-level milestones for language, or
// nil if none are defined yet.
func CEFRMarkers(language string) []CEFRMarker {
	return cefrMarkersByLanguage[language]
}

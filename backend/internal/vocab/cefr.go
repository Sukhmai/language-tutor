package vocab

// CEFRMarker is one proficiency-level milestone plotted on the vocabulary
// progress dashboard, expressed as a vocabulary-size threshold (standard
// reference figures for functional-to-fluent Spanish reading vocabulary,
// capped by ProbeMaxRank -- the same 20000-word ceiling the probe and its
// frequency dictionary already share).
type CEFRMarker struct {
	Level     string
	WordCount int32
}

// cefrMarkersByLanguage holds the marker sets seen so far. Only Spanish is
// populated -- language is still taken as a parameter (per the
// language-agnostic architecture direction in CLAUDE.md) so a second
// language's markers slot in here without touching any caller.
var cefrMarkersByLanguage = map[string][]CEFRMarker{
	"es": {
		{Level: "A1", WordCount: 500},
		{Level: "A2", WordCount: 1000},
		{Level: "B1", WordCount: 2000},
		{Level: "B2", WordCount: 4000},
		{Level: "C1", WordCount: 8000},
		{Level: "C2", WordCount: 16000},
	},
}

// CEFRMarkers returns the proficiency-level milestones for language, or
// nil if none are defined yet.
func CEFRMarkers(language string) []CEFRMarker {
	return cefrMarkersByLanguage[language]
}

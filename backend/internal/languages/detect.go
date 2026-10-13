package languages

import (
	"strings"
	"unicode"
)

// Frequent function words used for a conservative caption-language guess.
// A word shared by enabled languages contributes no evidence to either.
var stopwords = map[string]map[string]struct{}{
	"es": wordSet("de la que el en y los se del las un por con una su para es al lo como más pero sus le ya este porque esta entre cuando muy sin sobre también hasta hay donde quien desde todo nos durante estoy tengo qué cómo"),
	"en": wordSet("the of and to in is that it for was on are as with his they at be this from have or by had not but what all were when we there can an your which their said if do will each about how up out them then she many some so these would into has more her like him could than been its who now my made over did only way may just very after where most know"),
	"fr": wordSet("je tu il elle nous vous ils elles est sont dans avec pas plus qui des du aux cette ces mon ma mes ton ta tes notre votre leurs avoir être mais quand où alors avait étaient leur lequel dont ainsi parce"),
	"de": wordSet("der die das und ist ich du er sie wir ihr nicht ein eine einem einen einer mit auf für von zu im am auch aber noch schon wenn dann haben hat war sind wird werden kann können als bei nach aus dem den des sich"),
	"it": wordSet("il lo gli le che di da un uno una per con sono siamo siete era erano ho hai hanno anche come non più questo questa quello quella molto dove quando perché però della degli nel nella sul sulla"),
}

func wordSet(words string) map[string]struct{} {
	set := map[string]struct{}{}
	for _, word := range strings.Fields(words) {
		set[word] = struct{}{}
	}
	return set
}

const (
	minDetectionHits  = 20
	minDetectionShare = 0.8
)

// DetectText guesses which supported language sample is written in by
// counting function words. confidence is the winning language's share of all
// function-word hits. It returns "" when the sample is too short or the
// languages are too evenly mixed to call, so callers keep their existing
// assumption instead of acting on a coin flip.
func DetectText(sample string) (language string, confidence float64) {
	hits := map[string]int{}
	total := 0
	codes := Codes()
	for _, word := range strings.FieldsFunc(strings.ToLower(sample), func(r rune) bool {
		return !unicode.IsLetter(r)
	}) {
		matched := ""
		for _, code := range codes {
			set := stopwords[code]
			if _, ok := set[word]; ok {
				if matched != "" {
					matched = ""
					break
				}
				matched = code
			}
		}
		if matched != "" {
			hits[matched]++
			total++
		}
	}
	if total < minDetectionHits {
		return "", 0
	}
	for code, count := range hits {
		if share := float64(count) / float64(total); share >= minDetectionShare {
			return code, share
		}
	}
	return "", 0
}

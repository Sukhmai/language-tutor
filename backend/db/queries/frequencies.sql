-- name: GetLemmaFrequencies :many
SELECT lemma, frequency
FROM lemma_frequencies
WHERE language = $1 AND lemma = ANY(@lemmas::text[]);

-- name: UpsertLemmaFrequency :exec
INSERT INTO lemma_frequencies (language, lemma, frequency)
VALUES ($1, $2, $3)
ON CONFLICT (language, lemma) DO UPDATE SET frequency = EXCLUDED.frequency;

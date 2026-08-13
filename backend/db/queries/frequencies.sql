-- name: GetLemmaFrequencies :many
SELECT lemma, frequency, rank
FROM lemma_frequencies
WHERE language = $1 AND lemma = ANY(@lemmas::text[]);

-- name: UpsertLemmaFrequency :exec
INSERT INTO lemma_frequencies (language, lemma, frequency, rank)
VALUES ($1, $2, $3, $4)
ON CONFLICT (language, lemma) DO UPDATE SET frequency = EXCLUDED.frequency, rank = EXCLUDED.rank;

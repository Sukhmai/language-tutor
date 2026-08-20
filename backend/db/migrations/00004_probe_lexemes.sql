-- +goose Up
-- The Yes/No vocabulary probe deliberately uses a stricter population than
-- lemma_frequencies. Frequency data includes names and subtitle noise that
-- remain useful for annotating a user's text, but should neither be tested
-- nor inferred as known vocabulary. This offline-seeded table contains only
-- dictionary-validated, non-proper-name lemmas and gives that population its
-- own dense difficulty rank.
CREATE TABLE probe_lexemes (
    language TEXT NOT NULL,
    lemma    TEXT NOT NULL,
    rank     INT  NOT NULL CHECK (rank > 0),
    PRIMARY KEY (language, lemma),
    UNIQUE (language, rank),
    FOREIGN KEY (language, lemma) REFERENCES lemma_frequencies (language, lemma)
);

CREATE INDEX ON probe_lexemes (language, rank);

-- +goose Down
DROP TABLE IF EXISTS probe_lexemes;

-- +goose Up

-- Keep dictionary-backed and LLM-generated senses in the same relation so
-- text_tokens, word_contexts, and user_words can continue to share one FK.
-- The lifecycle fields keep provisional model output out of canonical-only
-- consumers until it is reviewed or promoted.
ALTER TABLE lexeme_senses
    ADD COLUMN source TEXT NOT NULL DEFAULT 'dictionary'
        CHECK (source IN ('dictionary', 'llm')),
    ADD COLUMN status TEXT NOT NULL DEFAULT 'canonical'
        CHECK (status IN ('canonical', 'provisional', 'rejected'));

CREATE INDEX lexeme_senses_lexeme_status_rank_idx
    ON lexeme_senses (lexeme_id, status, sense_rank);

-- +goose Down

DROP INDEX lexeme_senses_lexeme_status_rank_idx;
ALTER TABLE lexeme_senses
    DROP COLUMN status,
    DROP COLUMN source;

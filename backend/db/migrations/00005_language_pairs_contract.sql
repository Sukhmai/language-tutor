-- +goose Up
-- Contract phase: the pair-aware application is deployed and populates the
-- new target_language columns. Replace source-only uniqueness so one source
-- lexeme may safely have separate senses/cards for multiple target languages.
ALTER TABLE lexeme_senses DROP CONSTRAINT lexeme_senses_lexeme_id_sense_rank_key;
ALTER TABLE user_words DROP CONSTRAINT user_words_user_id_lexeme_id_key;
ALTER TABLE user_vocab_ability DROP CONSTRAINT user_vocab_ability_pkey;
ALTER TABLE user_lemma_probe_evidence DROP CONSTRAINT user_lemma_probe_evidence_pkey;
DROP INDEX practice_sessions_one_active_per_language;

-- +goose Down
-- Reverting after multiple target languages have been used may fail because
-- the old keys collapse distinct course rows. Restore old keys first so a
-- conflict fails visibly instead of discarding learner state.
ALTER TABLE lexeme_senses ADD CONSTRAINT lexeme_senses_lexeme_id_sense_rank_key UNIQUE (lexeme_id, sense_rank);
ALTER TABLE user_words ADD CONSTRAINT user_words_user_id_lexeme_id_key UNIQUE (user_id, lexeme_id);
ALTER TABLE user_vocab_ability ADD CONSTRAINT user_vocab_ability_pkey PRIMARY KEY (user_id, language);
ALTER TABLE user_lemma_probe_evidence ADD CONSTRAINT user_lemma_probe_evidence_pkey PRIMARY KEY (user_id, language, lemma);
CREATE UNIQUE INDEX practice_sessions_one_active_per_language
    ON practice_sessions (user_id, language) WHERE status = 'active';

-- +goose Up
-- Probe assessment results can materialize more than one POS for a lemma, but
-- only the primary POS receives a verification review card. Older probe runs
-- copied the primary card's initial due date onto every materialized POS,
-- leaving secondary entries looking overdue even though they were never
-- independently scheduled.
UPDATE user_words uw
SET next_review_at = NULL
FROM lexemes lx
WHERE lx.id = uw.lexeme_id
  AND NOT lx.is_primary_lemma
  AND EXISTS (
    SELECT 1
    FROM user_word_sources uws
    WHERE uws.user_word_id = uw.id
      AND uws.source = 'probe'
  )
  AND NOT EXISTS (
    SELECT 1
    FROM review_cards rc
    WHERE rc.user_word_id = uw.id
  );

-- +goose Down
-- The removed timestamps did not represent real review cards, so there is no
-- valid schedule to restore.

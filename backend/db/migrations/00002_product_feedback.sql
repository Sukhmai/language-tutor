-- +goose Up
CREATE TABLE product_feedback (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category    TEXT        NOT NULL
                            CHECK (category IN ('bug', 'idea', 'confusing', 'other')),
    message     TEXT        NOT NULL
                            CHECK (char_length(message) BETWEEN 1 AND 4000),
    route       TEXT        NOT NULL DEFAULT ''
                            CHECK (char_length(route) <= 500),
    language    TEXT        NOT NULL
                            CHECK (char_length(language) BETWEEN 1 AND 35),
    source      TEXT        NOT NULL
                            CHECK (source IN ('desktop_menu', 'mobile_sheet')),
    reviewed_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX product_feedback_unreviewed_created_at
    ON product_feedback (created_at DESC)
    WHERE reviewed_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS product_feedback;

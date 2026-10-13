-- +goose Up
-- A link grants access only to a preview and an explicit copy operation.
-- Revocation keeps the row for audit and invalidates the URL immediately.
CREATE TABLE thread_shares (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id UUID NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX thread_shares_one_active_per_thread
    ON thread_shares (thread_id) WHERE revoked_at IS NULL;

-- A learner imports a particular share at most once, including under retries.
CREATE TABLE thread_share_imports (
    share_id UUID NOT NULL REFERENCES thread_shares(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    thread_id UUID NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (share_id, user_id),
    UNIQUE (thread_id)
);

-- +goose Down
DROP TABLE thread_share_imports;
DROP TABLE thread_shares;

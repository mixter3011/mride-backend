CREATE TABLE avatar_cleanup_jobs (
    object_key text PRIMARY KEY,
    delete_after timestamptz NOT NULL
);

CREATE INDEX avatar_cleanup_jobs_due_idx ON avatar_cleanup_jobs (delete_after);
CREATE INDEX upload_intents_abandoned_idx ON upload_intents (kind, created_at) WHERE consumed_at IS NULL;

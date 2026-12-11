ALTER TABLE users ADD COLUMN IF NOT EXISTS account_deleted_at timestamptz;

CREATE TABLE account_deletion_audits (
    account_digest text PRIMARY KEY,
    deleted_at timestamptz NOT NULL
);

CREATE TABLE account_object_cleanup_jobs (
    storage_kind text NOT NULL CHECK (storage_kind IN ('avatar', 'driver_document')),
    object_key text NOT NULL,
    delete_after timestamptz NOT NULL,
    PRIMARY KEY (storage_kind, object_key)
);

CREATE INDEX account_object_cleanup_due_idx ON account_object_cleanup_jobs (delete_after);

ALTER TABLE notification_preferences ADD COLUMN IF NOT EXISTS reminder_lead_minutes integer NOT NULL DEFAULT 30;
ALTER TABLE notification_preferences ADD CONSTRAINT notification_preference_reminder_lead_check
    CHECK (reminder_lead_minutes IN (10, 15, 30, 60));

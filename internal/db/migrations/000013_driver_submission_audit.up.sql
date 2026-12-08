CREATE TABLE driver_submission_audits (
    id uuid PRIMARY KEY,
    driver_user_id bigint NOT NULL REFERENCES driver_profiles(user_id) ON DELETE CASCADE,
    document_count integer NOT NULL CHECK (document_count BETWEEN 1 AND 3),
    created_at timestamptz NOT NULL
);

CREATE INDEX driver_submission_audits_owner_created_idx
    ON driver_submission_audits (driver_user_id, created_at DESC);

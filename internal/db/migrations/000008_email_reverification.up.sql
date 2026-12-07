CREATE TABLE account_email_verifications (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    email text NOT NULL,
    last_verified_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, email)
);

-- Keep the existing constraint in place for rolling rollback. The new type is
-- stored as a separate purpose value without changing any existing OTP rows.
ALTER TABLE otp_challenges ADD COLUMN is_recovery boolean NOT NULL DEFAULT false;
CREATE INDEX otp_challenges_recovery_scope_idx
    ON otp_challenges (user_id, created_at DESC, id DESC) WHERE is_recovery;

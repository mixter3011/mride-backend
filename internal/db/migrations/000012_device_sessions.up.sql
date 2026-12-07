ALTER TABLE device_tokens
    ADD COLUMN auth_session_id uuid REFERENCES auth_refresh_families(id) ON DELETE SET NULL;

CREATE INDEX device_tokens_session_idx ON device_tokens (user_id, auth_session_id) WHERE is_active;

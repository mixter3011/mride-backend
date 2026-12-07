DROP INDEX device_tokens_session_idx;
ALTER TABLE device_tokens DROP COLUMN auth_session_id;

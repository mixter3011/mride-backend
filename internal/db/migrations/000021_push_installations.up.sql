ALTER TABLE device_tokens ADD COLUMN IF NOT EXISTS device_id varchar(128);
CREATE UNIQUE INDEX IF NOT EXISTS device_tokens_active_installation
    ON device_tokens (user_id, platform, device_id)
    WHERE device_id IS NOT NULL AND is_active;

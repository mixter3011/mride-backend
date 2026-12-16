DROP INDEX IF EXISTS device_tokens_active_installation;
ALTER TABLE device_tokens DROP COLUMN IF EXISTS device_id;

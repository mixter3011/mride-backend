ALTER TABLE users
    DROP CONSTRAINT users_avatar_metadata_check,
    DROP COLUMN avatar_updated_at,
    DROP COLUMN avatar_source,
    DROP COLUMN avatar_key;

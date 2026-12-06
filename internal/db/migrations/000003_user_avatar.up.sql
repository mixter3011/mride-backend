ALTER TABLE users
    ADD COLUMN avatar_key text,
    ADD COLUMN avatar_source text NOT NULL DEFAULT 'none',
    ADD COLUMN avatar_updated_at timestamptz,
    ADD CONSTRAINT users_avatar_metadata_check CHECK (
        (avatar_source = 'none' AND avatar_key IS NULL)
        OR
        (avatar_source = 'upload' AND avatar_key IS NOT NULL AND length(avatar_key) > 0 AND avatar_updated_at IS NOT NULL)
    );

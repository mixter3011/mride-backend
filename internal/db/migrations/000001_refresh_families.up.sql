CREATE TABLE auth_refresh_families (
    id uuid PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    rotating boolean NOT NULL DEFAULT false,
    legacy boolean NOT NULL DEFAULT false
);
CREATE INDEX auth_refresh_families_user_idx ON auth_refresh_families (user_id);

CREATE TABLE auth_refresh_tokens (
    digest char(64) PRIMARY KEY,
    family_id uuid NOT NULL REFERENCES auth_refresh_families(id) ON DELETE CASCADE,
    used_at timestamptz
);
CREATE INDEX auth_refresh_tokens_family_idx ON auth_refresh_tokens (family_id);

CREATE TABLE ride_idempotency (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    key_digest bytea NOT NULL CHECK (octet_length(key_digest) = 32),
    request_digest bytea NOT NULL CHECK (octet_length(request_digest) = 32),
    response bytea NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, key_digest)
);

CREATE INDEX ride_idempotency_expires_at_idx ON ride_idempotency (expires_at);

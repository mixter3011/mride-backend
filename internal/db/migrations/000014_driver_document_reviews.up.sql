CREATE TABLE driver_document_reviews (
    document_id bigint PRIMARY KEY REFERENCES driver_documents(id) ON DELETE CASCADE,
    next_attempt_at timestamptz NOT NULL,
    reviewed_at timestamptz,
    expires_on date,
    content_sha256 bytea CHECK (content_sha256 IS NULL OR octet_length(content_sha256) = 32),
    findings jsonb NOT NULL DEFAULT '[]'::jsonb
);

CREATE INDEX driver_document_reviews_hash_idx
    ON driver_document_reviews (content_sha256) WHERE content_sha256 IS NOT NULL;

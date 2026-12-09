CREATE TABLE driver_expiry_reminders (
    document_id bigint NOT NULL REFERENCES driver_documents(id) ON DELETE CASCADE,
    expires_on date NOT NULL,
    lead_days integer NOT NULL CHECK (lead_days IN (14, 7, 1)),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (document_id, expires_on, lead_days)
);

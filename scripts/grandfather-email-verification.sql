-- Use psql -X with -v allowed_email_domains=<production allowlist> and
-- -v before=<cutover timestamp with offset>. The default is a read-only count.
-- Repeat with -v apply=true to insert up to 1,000 missing verifications per run.
\set ON_ERROR_STOP on
\if :{?apply}
\else
    \set apply false
\endif

\if :apply
BEGIN;
\else
BEGIN READ ONLY;
\endif

WITH allowed_domains AS (
    SELECT lower(regexp_replace(domain, '^[[:space:]]+|[[:space:]]+$', '', 'g')) AS domain
    FROM regexp_split_to_table(:'allowed_email_domains', ',') AS domains(domain)
), eligible AS (
    SELECT users.id, address.email
    FROM users
    CROSS JOIN LATERAL (SELECT lower(trim(users.email)) AS email) AS address
    WHERE users.created_at < :'before'::timestamptz
      AND address.email ~ '^[^@[:space:][:cntrl:]<>()]+@[^@]+$'
      AND split_part(address.email, '@', 2) IN (SELECT domain FROM allowed_domains)
      AND NOT EXISTS (
          SELECT 1 FROM account_email_verifications verification
          WHERE verification.user_id = users.id AND verification.email = address.email
      )
)
\if :apply
, inserted AS (
    INSERT INTO account_email_verifications (user_id, email, last_verified_at)
    SELECT id, email, statement_timestamp()
    FROM eligible
    ORDER BY id
    LIMIT 1000
    ON CONFLICT (user_id, email) DO NOTHING
    RETURNING 1
)
SELECT count(*) AS inserted_verifications FROM inserted;
\else
SELECT count(*) AS eligible_accounts FROM eligible;
\endif

COMMIT;

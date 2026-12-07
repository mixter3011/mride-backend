DROP TRIGGER users_claim_normalized_email ON users;
DROP FUNCTION mride_claim_normalized_email();
DROP INDEX users_normalized_email_uidx;
DROP INDEX users_email_lookup_idx;
ALTER TABLE users DROP COLUMN normalized_email;

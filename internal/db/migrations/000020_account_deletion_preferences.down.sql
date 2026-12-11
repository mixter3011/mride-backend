ALTER TABLE notification_preferences DROP COLUMN reminder_lead_minutes;
DROP TABLE account_object_cleanup_jobs;
DROP TABLE account_deletion_audits;
ALTER TABLE users DROP COLUMN account_deleted_at;

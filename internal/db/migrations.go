package db

import (
	"embed"
	"fmt"
	"io/fs"

	"gorm.io/gorm"
)

//go:embed migrations/*.up.sql
var migrations embed.FS

func applyMigrations(db *gorm.DB) error {
	paths, err := fs.Glob(migrations, "migrations/*.up.sql")
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", 48310951).Error; err != nil {
			return err
		}
		if err := tx.Exec("CREATE TABLE IF NOT EXISTS mride_schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())").Error; err != nil {
			return err
		}
		for _, path := range paths {
			var applied bool
			if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM mride_schema_migrations WHERE version = ?)", path).Scan(&applied).Error; err != nil {
				return err
			}
			if applied {
				continue
			}
			sql, err := migrations.ReadFile(path)
			if err != nil {
				return err
			}
			if err := tx.Exec(string(sql)).Error; err != nil {
				return fmt.Errorf("migration %s: %w", path, err)
			}
			if err := tx.Exec("INSERT INTO mride_schema_migrations (version) VALUES (?)", path).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"mride-backend/internal/utils"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	dsn := os.Getenv("DB_URL")
	if dsn == "" {
		return fmt.Errorf("DB_URL is required")
	}
	policy, err := utils.NewEmailPolicy(os.Getenv("ALLOWED_EMAIL_DOMAINS"), os.Getenv("ENV"), os.Getenv("TEST_EMAIL_ALLOWLIST"))
	if err != nil {
		return err
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("could not open the audit database")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("could not start the read-only audit")
	}
	defer tx.Rollback()
	if err := report(ctx, tx, policy, os.Stdout); err != nil {
		return fmt.Errorf("could not complete the account audit")
	}
	return nil
}

func report(ctx context.Context, tx *sql.Tx, policy utils.EmailPolicy, out io.Writer) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, email, count(*) OVER (PARTITION BY lower(trim(email)))
		FROM users
		ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()

	encoder := json.NewEncoder(out)
	for rows.Next() {
		var id int64
		var email string
		var matches int64
		if err := rows.Scan(&id, &email, &matches); err != nil {
			return err
		}
		issue := struct {
			UserID   int64 `json:"user_id"`
			Invalid  bool  `json:"invalid_email,omitempty"`
			Conflict bool  `json:"normalized_email_conflict,omitempty"`
		}{
			UserID: id, Invalid: policy.Check(email) != nil, Conflict: matches > 1,
		}
		if issue.Invalid || issue.Conflict {
			if err := encoder.Encode(issue); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}

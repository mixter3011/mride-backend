package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrRideIdempotencyConflict    = errors.New("idempotency key already used for a different ride request")
	ErrRideIdempotencyUnavailable = errors.New("ride idempotency storage unavailable")
)

const rideIdempotencyLifetime = 24 * time.Hour

type rideIdempotencyRecord struct {
	UserID        uint
	KeyDigest     []byte
	RequestDigest []byte
	Response      []byte
	ExpiresAt     time.Time
}

func (r *RideSvc) RunIdempotentRideMutation(ctx context.Context, userID uint, key string, fingerprint [32]byte, mutate func(*RideSvc) ([]byte, error)) ([]byte, error) {
	now := r.db.NowFunc().UTC()
	digest := sha256.Sum256([]byte(key))
	record := rideIdempotencyRecord{UserID: userID, KeyDigest: digest[:], RequestDigest: fingerprint[:],
		Response: []byte{}, ExpiresAt: now.Add(rideIdempotencyLifetime)}
	var response []byte
	var mutationErr error
	var afterCommit []func(*gorm.DB)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		claim := tx.Table("ride_idempotency").Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "key_digest"}},
			DoUpdates: clause.AssignmentColumns([]string{"request_digest", "response", "expires_at"}),
			Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "ride_idempotency.expires_at <= ?", Vars: []any{now}}}},
		}).Create(&record)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected == 0 {
			var stored rideIdempotencyRecord
			if err := tx.Table("ride_idempotency").Where("user_id = ? AND key_digest = ?", userID, digest[:]).Take(&stored).Error; err != nil {
				return err
			}
			if !bytes.Equal(stored.RequestDigest, fingerprint[:]) {
				return ErrRideIdempotencyConflict
			}
			response = stored.Response
			return nil
		}

		// The claim and successful mutation share one commit. A concurrent claim
		// waits for the first transaction and can then read its completed response.
		transactional := *r
		transactional.db = tx
		transactional.rideAfterCommit = &afterCommit
		response, mutationErr = mutate(&transactional)
		if mutationErr != nil {
			return mutationErr
		}
		return tx.Table("ride_idempotency").Where("user_id = ? AND key_digest = ?", userID, digest[:]).Update("response", response).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		if mutationErr != nil || errors.Is(err, ErrRideIdempotencyConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %w", ErrRideIdempotencyUnavailable, err)
	}
	for _, effect := range afterCommit {
		effect(r.db)
	}
	return response, nil
}

func (r *RideSvc) PruneRideIdempotency(ctx context.Context) error {
	db := r.db.WithContext(ctx)
	now := db.NowFunc().UTC()
	return db.Exec(`DELETE FROM ride_idempotency WHERE expires_at <= ?
		AND (user_id, key_digest) IN (SELECT user_id, key_digest FROM ride_idempotency
		WHERE expires_at <= ? ORDER BY expires_at LIMIT 500)`, now, now).Error
}

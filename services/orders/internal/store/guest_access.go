package store

import (
	"context"
	"time"
)

func (*Store) SaveGuestKey(ctx context.Context, db DBTX, id string, hash []byte, until time.Time) error {
	_, err := db.Exec(ctx, `UPDATE orders SET guest_access_hash=$2, guest_access_until=$3 WHERE id=$1`, id, hash, until)
	return err
}

func (*Store) GuestKeyExpiry(ctx context.Context, db DBTX, id string, hash []byte, now time.Time) (time.Time, error) {
	var until time.Time
	err := db.QueryRow(ctx, `SELECT guest_access_until FROM orders WHERE id=$1 AND owner_user_id IS NULL
		AND guest_access_hash=$2 AND guest_access_until>$3`, id, hash, now).Scan(&until)
	return until, err
}

func (*Store) SaveGuestRecovery(ctx context.Context, db DBTX, id string, hash []byte, until time.Time) error {
	_, err := db.Exec(ctx, `UPDATE orders SET guest_recovery_hash=$2, guest_recovery_until=$3 WHERE id=$1`, id, hash, until)
	return err
}

func (*Store) RedeemGuestRecovery(ctx context.Context, db DBTX, id string, codeHash, keyHash []byte, now, until time.Time) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE orders SET guest_access_hash=$3, guest_access_until=$4,
		guest_recovery_hash=NULL, guest_recovery_until=NULL
		WHERE id=$1 AND owner_user_id IS NULL AND guest_recovery_hash=$2 AND guest_recovery_until>$5`,
		id, codeHash, keyHash, until, now)
	return tag.RowsAffected() == 1, err
}

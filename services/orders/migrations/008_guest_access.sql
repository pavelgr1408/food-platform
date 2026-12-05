ALTER TABLE orders
    ADD COLUMN guest_access_hash BYTEA,
    ADD COLUMN guest_access_until TIMESTAMPTZ,
    ADD COLUMN guest_recovery_hash BYTEA,
    ADD COLUMN guest_recovery_until TIMESTAMPTZ;

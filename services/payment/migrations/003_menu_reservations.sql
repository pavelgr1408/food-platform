ALTER TABLE payment_orders ADD COLUMN items jsonb;

-- Existing courier attempts may already have reached the gateway.
ALTER TABLE payments ADD COLUMN menu_checked boolean NOT NULL DEFAULT true;
ALTER TABLE payments ALTER COLUMN menu_checked SET DEFAULT false;

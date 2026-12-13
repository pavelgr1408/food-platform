CREATE TABLE menu_reservations (
    restaurant_id uuid NOT NULL REFERENCES menus (restaurant_id) ON DELETE CASCADE,
    order_id uuid NOT NULL,
    items jsonb NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (restaurant_id, order_id)
);
CREATE INDEX menu_reservations_expiry_idx ON menu_reservations (expires_at);

CREATE TABLE menu_replica (
    restaurant_id uuid PRIMARY KEY,
    version bigint NOT NULL CHECK (version >= 1),
    observed_at timestamptz NOT NULL,
    snapshot jsonb NOT NULL
);

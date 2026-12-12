CREATE TABLE restaurant_availability_replica (
    restaurant_id uuid PRIMARY KEY,
    version bigint NOT NULL CHECK (version > 0),
    observed_at timestamptz NOT NULL,
    snapshot jsonb NOT NULL
);

-- Сериализует публикацию снимков между экземплярами restaurant-service.
CREATE TABLE restaurant_availability_clock (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    version bigint NOT NULL DEFAULT 0,
    refreshed_at timestamptz
);

INSERT INTO restaurant_availability_clock DEFAULT VALUES;

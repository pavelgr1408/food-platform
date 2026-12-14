-- Readers hold a short local lease on the committed epoch. FOR SHARE excludes new
-- leases once a writer takes the row lock. Every access change waits out old leases
-- inside its transaction, then publishes a fresh epoch atomically with the change.
CREATE TABLE auth_validation_epoch (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    epoch uuid NOT NULL DEFAULT gen_random_uuid(),
    writer xid8
);
INSERT INTO auth_validation_epoch DEFAULT VALUES;

-- Initial roles and bindings of a newly inserted user cannot invalidate a
-- positive cache entry. Remember the creation transaction to skip that case.
ALTER TABLE users ADD COLUMN validation_created_in xid8;
ALTER TABLE users ALTER COLUMN validation_created_in SET DEFAULT pg_current_xact_id();

CREATE FUNCTION auth_change_validation_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' AND TG_TABLE_NAME IN ('user_roles', 'user_restaurants') THEN
        IF EXISTS (SELECT 1 FROM users WHERE id = NEW.user_id
                   AND validation_created_in = pg_current_xact_id()) THEN
            RETURN NULL;
        END IF;
    END IF;
    UPDATE auth_validation_epoch
    SET epoch = gen_random_uuid(), writer = pg_current_xact_id()
    WHERE singleton AND writer IS DISTINCT FROM pg_current_xact_id();
    IF FOUND THEN
        PERFORM pg_sleep(1);
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER auth_users_validation_change
AFTER UPDATE OF id, phone, status OR DELETE ON users
FOR EACH ROW EXECUTE FUNCTION auth_change_validation_epoch();

CREATE TRIGGER auth_roles_validation_change
AFTER INSERT OR UPDATE OR DELETE ON user_roles
FOR EACH ROW EXECUTE FUNCTION auth_change_validation_epoch();

CREATE TRIGGER auth_restaurants_validation_change
AFTER INSERT OR UPDATE OR DELETE ON user_restaurants
FOR EACH ROW EXECUTE FUNCTION auth_change_validation_epoch();

CREATE TRIGGER auth_users_validation_truncate
AFTER TRUNCATE ON users
FOR EACH STATEMENT EXECUTE FUNCTION auth_change_validation_epoch();

CREATE TRIGGER auth_roles_validation_truncate
AFTER TRUNCATE ON user_roles
FOR EACH STATEMENT EXECUTE FUNCTION auth_change_validation_epoch();

CREATE TRIGGER auth_restaurants_validation_truncate
AFTER TRUNCATE ON user_restaurants
FOR EACH STATEMENT EXECUTE FUNCTION auth_change_validation_epoch();

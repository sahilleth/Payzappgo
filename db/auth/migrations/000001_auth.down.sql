BEGIN;
LOCK TABLE users IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN IF EXISTS(SELECT FROM users) THEN RAISE EXCEPTION 'auth database populated'; END IF; END $$;
DROP TABLE security_events,refresh_tokens,refresh_sessions,users;
DROP FUNCTION touch_user();
COMMIT;

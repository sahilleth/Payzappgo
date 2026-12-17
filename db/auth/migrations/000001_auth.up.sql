BEGIN;
CREATE TABLE users (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 email text UNIQUE NOT NULL CHECK(email=lower(btrim(email)) AND length(email) BETWEEN 3 AND 254),
 password_hash text NOT NULL CHECK(length(password_hash)<=256 AND password_hash LIKE '$argon2id$%'),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled')),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE FUNCTION touch_user() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN NEW.updated_at:=clock_timestamp(); RETURN NEW; END $$;
CREATE TRIGGER touch BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION touch_user();
CREATE TABLE refresh_sessions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 user_id uuid NOT NULL REFERENCES users(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL CHECK(expires_at>created_at),
 revoked_at timestamptz,
 reason text NOT NULL DEFAULT '' CHECK(reason IN ('','reuse','logout','logout_all')),
 CHECK((revoked_at IS NULL)=(reason=''))
);
CREATE INDEX sessions_user ON refresh_sessions(user_id);
CREATE TABLE refresh_tokens (
 digest bytea PRIMARY KEY CHECK(octet_length(digest)=32),
 session_id uuid NOT NULL REFERENCES refresh_sessions(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL CHECK(expires_at>created_at),
 consumed_at timestamptz,
 replacement bytea UNIQUE,
 CHECK((consumed_at IS NULL)=(replacement IS NULL) AND replacement IS DISTINCT FROM digest),
 UNIQUE(session_id,digest),
 FOREIGN KEY(session_id,replacement) REFERENCES refresh_tokens(session_id,digest) DEFERRABLE INITIALLY DEFERRED
);
CREATE UNIQUE INDEX one_live_token ON refresh_tokens(session_id) WHERE consumed_at IS NULL;
CREATE TABLE security_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 session_id uuid NOT NULL REFERENCES refresh_sessions(id),
 kind text NOT NULL CHECK(kind IN ('login','rotate','reuse','logout','logout_all')),
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX events_session ON security_events(session_id,id);
COMMIT;

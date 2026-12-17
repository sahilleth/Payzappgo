-- name: Register :one
INSERT INTO users(email,password_hash) VALUES($1,$2) RETURNING id,email,created_at;
-- name: Credentials :one
SELECT id,password_hash,status FROM users WHERE email=$1;
-- name: Profile :one
SELECT u.id,u.email,u.created_at,u.status,s.revoked_at,s.expires_at FROM users u JOIN refresh_sessions s ON s.user_id=u.id WHERE u.id = @owner AND s.id = @sid;
-- name: LockUser :one
SELECT status FROM users WHERE id=$1 FOR UPDATE;
-- name: StartSession :one
INSERT INTO refresh_sessions(user_id,expires_at) VALUES($1,$2) RETURNING id;
-- name: Resolve :one
SELECT s.user_id,s.id FROM refresh_sessions s JOIN refresh_tokens t ON s.id=t.session_id WHERE t.digest=$1;
-- name: LockSession :one
SELECT * FROM refresh_sessions WHERE id=$1 AND user_id=$2 FOR UPDATE;
-- name: Token :one
SELECT consumed_at,expires_at FROM refresh_tokens WHERE digest=$1 AND session_id=$2 FOR UPDATE;
-- name: Consume :execrows
UPDATE refresh_tokens SET consumed_at=clock_timestamp(),replacement=$2 WHERE digest=$1 AND consumed_at IS NULL;
-- name: AddToken :exec
INSERT INTO refresh_tokens(digest,session_id,expires_at) VALUES($1,$2,$3);
-- name: Revoke :exec
WITH changed AS (
 UPDATE refresh_sessions SET revoked_at=clock_timestamp(),reason = @why
 WHERE user_id = @owner AND (@all_sessions::boolean OR refresh_sessions.id = @sid) AND revoked_at IS NULL RETURNING refresh_sessions.id,reason
) INSERT INTO security_events(session_id,kind) SELECT id,reason FROM changed;
-- name: Event :exec
INSERT INTO security_events(session_id,kind) VALUES($1,$2);

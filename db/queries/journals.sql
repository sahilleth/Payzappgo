-- name: Draft :one
INSERT INTO transactions(reference,description,currency) VALUES ($1,$2,$3) RETURNING *;

-- name: Journal :one
SELECT * FROM transactions WHERE id=$1;

-- name: ByReference :one
SELECT * FROM transactions WHERE reference=$1;

-- name: State :one
SELECT state FROM transactions WHERE id=$1;

-- name: LockJournal :one
SELECT * FROM transactions WHERE id=$1 FOR UPDATE;

-- name: Post :one
UPDATE transactions SET state='posted' WHERE id=$1 AND state='draft' RETURNING *;

-- name: Void :one
UPDATE transactions SET state='void' WHERE id=$1 AND state='draft' RETURNING *;

-- name: Reversal :one
INSERT INTO transactions(reference,currency,reversal_of)
SELECT @ref::text,currency,id FROM transactions WHERE id = @original::uuid AND state='posted'
RETURNING *;

-- name: AddLine :one
INSERT INTO entries(transaction_id,account_id,currency,direction,amount)
VALUES ($1,$2,$3,$4,$5) RETURNING *;

-- name: Lines :many
SELECT * FROM entries WHERE transaction_id=$1 ORDER BY id;

-- name: Entries :many
SELECT * FROM entries WHERE account_id = @account_id
AND (@before_id::bigint=0 OR id < @before_id) ORDER BY id DESC LIMIT @page_size::int;

-- name: History :many
SELECT e.* FROM entries e JOIN transactions t ON t.id=e.transaction_id
WHERE e.account_id = @account_id AND t.state='posted'
ORDER BY t.posted_at DESC,e.id DESC LIMIT @page_size::int;

-- name: CopyInverse :exec
INSERT INTO entries(transaction_id,account_id,currency,direction,amount)
SELECT @target::uuid,account_id,currency,
       CASE direction WHEN 'debit' THEN 'credit'::entry_direction ELSE 'debit'::entry_direction END,amount
FROM entries WHERE transaction_id = @original::uuid ORDER BY id;

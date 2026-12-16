-- name: AddLine :one
INSERT INTO entries(transaction_id,account_id,currency,direction,amount)
VALUES ($1,$2,$3,$4,$5) RETURNING *;

-- name: Lines :many
SELECT * FROM entries WHERE transaction_id=$1 ORDER BY id LIMIT 101;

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

-- name: JournalSize :one
SELECT count(*) FROM entries WHERE transaction_id=$1;

-- name: HistoryAnchor :one
SELECT t.posted_at FROM entries e
JOIN transactions t ON t.id=e.transaction_id
JOIN accounts a ON e.account_id=a.id
WHERE a.owner_id = @owner::uuid AND e.account_id = @wallet::uuid
AND e.id = @anchor::bigint AND t.state='posted';

-- name: PostedPage :many
SELECT e.id,e.transaction_id,e.direction,e.amount,e.currency,
       t.reference,t.posted_at,t.reversal_of,
       (t.description='sandbox-deposit')::boolean AS deposit,
       (t.description='wallet-transfer')::boolean AS is_transfer
FROM entries e JOIN transactions t ON t.id=e.transaction_id
JOIN accounts a ON e.account_id=a.id
WHERE a.owner_id = @owner::uuid AND e.account_id = @wallet::uuid AND t.state='posted'
AND (@ref::text='' OR t.reference = @ref)
AND (@anchor::bigint=0 OR (t.posted_at,e.id) < (@stamp::timestamptz,@anchor))
ORDER BY t.posted_at DESC,e.id DESC LIMIT @size::int;

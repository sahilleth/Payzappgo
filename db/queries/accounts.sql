-- name: CreateWallet :one
INSERT INTO accounts(owner_id,name,currency,kind)
VALUES (@owner::uuid,@name,@currency,'liability') RETURNING *;

-- name: CreateSystem :one
INSERT INTO accounts(name,currency,kind) VALUES ($1,$2,$3) RETURNING *;

-- name: Account :one
SELECT * FROM accounts WHERE id=$1;

-- name: Wallet :one
SELECT * FROM accounts WHERE owner_id = @owner::uuid AND currency = @currency;

-- name: Wallets :many
SELECT * FROM accounts WHERE owner_id = @owner::uuid ORDER BY currency,id;

-- name: Balance :one
SELECT account_id,currency,balance::numeric AS amount FROM account_balances WHERE account_id=$1;

-- name: EnsureFunding :exec
INSERT INTO accounts(id,name,kind,currency)
VALUES (@id,'sandbox-settlement','asset',@currency)
ON CONFLICT (id) DO NOTHING;

-- name: LockWallet :one
-- Match the posting trigger's revision update lock mode, compatible with FK key shares.
SELECT * FROM accounts WHERE id=$1 FOR NO KEY UPDATE;

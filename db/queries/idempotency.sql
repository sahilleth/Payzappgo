-- name: ClaimMutation :exec
SELECT pg_advisory_xact_lock(@scope::bigint);

-- name: MutationResult :one
SELECT fingerprint,fingerprint_version,status_code,
 (CASE WHEN sha256(payload)=$4::bytea THEN ''::bytea ELSE payload END)::bytea AS body
FROM mutation_results WHERE owner_id=$1 AND operation=$2 AND key_digest=$3;

-- name: SaveMutation :exec
INSERT INTO mutation_results(owner_id,operation,key_digest,fingerprint,payload,journal_id)
VALUES ($1,$2,$3,$4,$5,$6);

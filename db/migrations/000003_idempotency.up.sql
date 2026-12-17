BEGIN;
-- A row exists only for a completed operation. In-flight claims are transaction locks.
CREATE TABLE mutation_results (
    owner_id uuid NOT NULL CHECK (owner_id <> '00000000-0000-0000-0000-000000000000'),
    operation text NOT NULL CHECK (operation IN ('create','deposit','transfer')),
    key_digest bytea NOT NULL CHECK (octet_length(key_digest)=32),
    fingerprint bytea NOT NULL CHECK (octet_length(fingerprint)=32),
    fingerprint_version smallint NOT NULL DEFAULT 1 CHECK (fingerprint_version=1),
    status_code integer NOT NULL DEFAULT 201 CHECK (status_code=201),
    payload bytea NOT NULL CHECK (octet_length(payload) BETWEEN 2 AND 4096),
    journal_id uuid REFERENCES transactions(id),
    created_at timestamptz NOT NULL DEFAULT transaction_timestamp(),
    completed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(owner_id,operation,key_digest),
    CHECK ((operation='create') = (journal_id IS NULL))
);
COMMENT ON TABLE mutation_results IS 'Completed v1 results retained indefinitely. Never expire with Redis.';
COMMIT;

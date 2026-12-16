BEGIN;
SET LOCAL search_path = public;

CREATE TYPE entry_direction AS ENUM ('debit','credit');
CREATE DOMAIN currency_code AS text CHECK (VALUE IN ('INR','USD'));
-- Unconstrained numeric preserves the input fraction until the check runs.
CREATE DOMAIN minor_amount AS numeric CHECK (
    VALUE BETWEEN 1 AND 9223372036854775807 AND VALUE = trunc(VALUE)
);

CREATE TABLE accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid,
    name text NOT NULL CHECK (btrim(name) <> ''),
    currency currency_code NOT NULL,
    kind text NOT NULL CHECK (kind IN ('asset','expense','liability','equity','revenue')),
    normal_balance entry_direction GENERATED ALWAYS AS
        (CASE WHEN kind IN ('asset','expense') THEN 'debit'::entry_direction
              ELSE 'credit'::entry_direction END) STORED,
    created_at timestamptz NOT NULL DEFAULT now(),
    revision bigint NOT NULL DEFAULT 0,
    CHECK (owner_id IS NULL OR kind = 'liability'),
    UNIQUE (id,currency)
);
CREATE UNIQUE INDEX wallet_owner_currency ON accounts(owner_id,currency) WHERE owner_id IS NOT NULL;

CREATE TABLE transactions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    reference text NOT NULL UNIQUE CHECK (btrim(reference) <> ''),
    description text NOT NULL DEFAULT '',
    currency currency_code NOT NULL,
    state text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft','posted','void')),
    reversal_of uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    posted_at timestamptz,
    revision bigint NOT NULL DEFAULT 0,
    CHECK ((state = 'posted') = (posted_at IS NOT NULL)),
    CHECK (reversal_of <> id),
    UNIQUE (id,currency),
    FOREIGN KEY (reversal_of,currency) REFERENCES transactions(id,currency)
);
CREATE UNIQUE INDEX posted_reversal ON transactions(reversal_of)
    WHERE state='posted' AND reversal_of IS NOT NULL;
CREATE INDEX journal_history ON transactions(posted_at DESC,id DESC) WHERE state='posted';

CREATE TABLE entries (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    transaction_id uuid NOT NULL,
    account_id uuid NOT NULL,
    currency currency_code NOT NULL,
    direction entry_direction NOT NULL,
    amount minor_amount NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (transaction_id,currency) REFERENCES transactions(id,currency),
    FOREIGN KEY (account_id,currency) REFERENCES accounts(id,currency)
);
CREATE INDEX entries_journal ON entries(transaction_id);
CREATE INDEX entries_account ON entries(account_id,id DESC);

CREATE VIEW account_balances AS
SELECT a.id AS account_id,a.name,a.currency,a.owner_id,
       coalesce(sum(CASE WHEN e.direction=a.normal_balance THEN e.amount ELSE -e.amount END)
                FILTER (WHERE t.state='posted'),0) AS balance
FROM accounts a LEFT JOIN entries e ON e.account_id=a.id
LEFT JOIN transactions t ON t.id=e.transaction_id GROUP BY a.id;

CREATE FUNCTION forbid_changes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'immutable ledger record' USING ERRCODE='23001';
END $$;
CREATE TRIGGER fixed_entries BEFORE UPDATE OR DELETE ON entries
    FOR EACH ROW EXECUTE FUNCTION forbid_changes();
CREATE TRIGGER fixed_accounts BEFORE DELETE ON accounts
    FOR EACH ROW EXECUTE FUNCTION forbid_changes();
CREATE TRIGGER fixed_transactions BEFORE DELETE ON transactions
    FOR EACH ROW EXECUTE FUNCTION forbid_changes();
CREATE TRIGGER keep_entries BEFORE TRUNCATE ON entries EXECUTE FUNCTION forbid_changes();
CREATE TRIGGER keep_accounts BEFORE TRUNCATE ON accounts EXECUTE FUNCTION forbid_changes();
CREATE TRIGGER keep_transactions BEFORE TRUNCATE ON transactions EXECUTE FUNCTION forbid_changes();

CREATE FUNCTION guard_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.id,NEW.owner_id,NEW.name,NEW.currency,NEW.kind,NEW.created_at)
       IS DISTINCT FROM (OLD.id,OLD.owner_id,OLD.name,OLD.currency,OLD.kind,OLD.created_at)
       OR NEW.revision <> OLD.revision+1 THEN
        RAISE EXCEPTION 'account identity is fixed' USING ERRCODE='23001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER account_identity BEFORE UPDATE ON accounts FOR EACH ROW EXECUTE FUNCTION guard_account();

-- A real row version fences stale snapshots, including REPEATABLE READ.
CREATE FUNCTION register_entry() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public,pg_temp AS $$
BEGIN
    UPDATE transactions SET revision=revision+1 WHERE id=NEW.transaction_id AND state='draft';
    IF NOT FOUND THEN
        RAISE EXCEPTION 'entries require a draft' USING ERRCODE='23514';
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER draft_only AFTER INSERT ON entries FOR EACH ROW EXECUTE FUNCTION register_entry();

CREATE FUNCTION guard_journal() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='INSERT' THEN
        IF NEW.state <> 'draft' THEN
            RAISE EXCEPTION 'start with a draft' USING ERRCODE='23514';
        END IF;
    ELSIF OLD.state <> 'draft' OR
        (NEW.id,NEW.reference,NEW.description,NEW.currency,NEW.created_at,NEW.reversal_of)
        IS DISTINCT FROM
        (OLD.id,OLD.reference,OLD.description,OLD.currency,OLD.created_at,OLD.reversal_of) THEN
        RAISE EXCEPTION 'journal is sealed' USING ERRCODE='23001';
    ELSIF NEW.state='posted' THEN
        NEW.posted_at := clock_timestamp();
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER journal_lifecycle BEFORE INSERT OR UPDATE ON transactions
    FOR EACH ROW EXECUTE FUNCTION guard_journal();

CREATE FUNCTION validate_posting() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public,pg_temp AS $$
DECLARE
    target uuid;
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM entries WHERE transaction_id=NEW.id
        HAVING count(DISTINCT account_id)>=2
           AND sum(CASE direction WHEN 'debit' THEN amount ELSE -amount END)=0
    ) THEN
        RAISE EXCEPTION 'incomplete or unbalanced journal' USING ERRCODE='23514';
    END IF;

    IF NEW.reversal_of IS NOT NULL AND (
        NOT EXISTS (SELECT 1 FROM transactions WHERE id=NEW.reversal_of AND state='posted')
        OR EXISTS (
            SELECT account_id,amount,direction FROM entries WHERE transaction_id=NEW.id
            EXCEPT ALL
            SELECT account_id,amount,CASE direction WHEN 'debit' THEN 'credit'::entry_direction
                ELSE 'debit'::entry_direction END FROM entries WHERE transaction_id=NEW.reversal_of
        ) OR (SELECT count(*) FROM entries WHERE transaction_id=NEW.id) <>
             (SELECT count(*) FROM entries WHERE transaction_id=NEW.reversal_of)
    ) THEN
        RAISE EXCEPTION 'expected exact inverse of posted journal' USING ERRCODE='23514';
    END IF;

    -- Serialize postings to the same accounts in UUID order before reading balances.
    FOR target IN SELECT DISTINCT account_id FROM entries WHERE transaction_id=NEW.id ORDER BY account_id
    LOOP
        UPDATE accounts SET revision=revision+1 WHERE id=target;
    END LOOP;
    IF EXISTS (
        SELECT 1 FROM account_balances WHERE account_id IN (
            SELECT account_id FROM entries WHERE transaction_id=NEW.id
        ) AND (abs(balance)>9223372036854775807 OR (owner_id IS NOT NULL AND balance<0))
    ) THEN
        RAISE EXCEPTION 'account balance outside permitted range' USING ERRCODE='23514';
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER check_posting AFTER UPDATE ON transactions
    FOR EACH ROW WHEN (NEW.state='posted') EXECUTE FUNCTION validate_posting();
COMMIT;

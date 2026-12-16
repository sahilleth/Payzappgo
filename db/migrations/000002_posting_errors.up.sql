BEGIN;
SET LOCAL search_path = public;

CREATE OR REPLACE FUNCTION validate_posting() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public,pg_temp AS $$
DECLARE
    target uuid;
    overdrawn boolean;
    out_of_range boolean;
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM entries WHERE transaction_id=NEW.id
        HAVING count(DISTINCT account_id)>=2
           AND sum(CASE direction WHEN 'debit' THEN amount ELSE -amount END)=0
    ) THEN
        RAISE EXCEPTION 'incomplete or unbalanced journal' USING ERRCODE='23514', CONSTRAINT='journal_balanced';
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
        RAISE EXCEPTION 'expected exact inverse of posted journal' USING ERRCODE='23514', CONSTRAINT='exact_reversal';
    END IF;

    -- Serialize postings to the same accounts in UUID order before reading balances.
    FOR target IN SELECT DISTINCT account_id FROM entries WHERE transaction_id=NEW.id ORDER BY account_id
    LOOP
        UPDATE accounts SET revision=revision+1 WHERE id=target;
    END LOOP;
    SELECT bool_or(owner_id IS NOT NULL AND balance<0),
           bool_or(abs(balance)>9223372036854775807)
      INTO overdrawn, out_of_range
      FROM account_balances
     WHERE account_id IN (SELECT account_id FROM entries WHERE transaction_id=NEW.id);
    IF overdrawn THEN
        RAISE EXCEPTION 'insufficient funds' USING ERRCODE='23514', CONSTRAINT='wallet_nonnegative';
    ELSIF out_of_range THEN
        RAISE EXCEPTION 'balance overflow' USING ERRCODE='23514', CONSTRAINT='balance_range';
    END IF;
    RETURN NULL;
END $$;
COMMIT;

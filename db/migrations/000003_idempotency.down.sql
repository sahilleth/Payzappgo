BEGIN;
LOCK TABLE mutation_results IN ACCESS EXCLUSIVE MODE;
-- Destructive on populated databases. Never discard the replay horizon silently.
DO $$ BEGIN
 IF EXISTS (SELECT FROM mutation_results) THEN
  RAISE EXCEPTION 'Cannot remove retained mutation results';
 END IF;
END $$;
DROP TABLE mutation_results;
COMMIT;

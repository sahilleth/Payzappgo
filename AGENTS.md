# PayzappGo engineering rules

Work only in this repository, module github.com/sahilleth/Payzappgo.
Never change origin (https://github.com/sahilleth/Payzappgo.git), commit or push without
explicit approval. Never stage secrets or private keys. Inspect ../payments-reference
(https://www.fiston.dev/code/payments.git) read-only using Git objects. Never switch its
branches, run generators there or edit it. Preserve licenses and attribution.

## Execution
- Implement one authorized chunk at a time. First read this file and docs/PROGRESS.md,
  inspect current code and corresponding reference branch, identify dependencies,
  compatibility, scope and acceptance criteria. Review source, tests, configuration,
  docs and infrastructure across episodes. Follow the user's roadmap for enhancements.
- Use real runtime implementations. Keep doubles in tests. Validate inputs, use least
  privilege and safe defaults, redact credentials and sensitive errors, bound operations
  and handle cancellation and graceful shutdown.
- Money uses integer minor units only. Require balanced double-entry postings, atomic
  financial transactions, ledger invariants, concurrency safety, double-spend prevention
  and idempotency. Use a transactional outbox, reliable consumers, bounded retries and
  explicit distributed failure handling.
- Format, vet, build, run meaningful unit, integration and race tests, fix failures and
  rerun affected checks. Test financial invariants and concurrent failures as applicable.
  Maintain README and docs/{ARCHITECTURE,PROGRESS,DECISIONS,API,REFERENCE_PARITY,SECURITY,DEPLOYMENT}.md.
  Report actual commands, outcomes, blockers, limitations, parity and suggested commit.
  Never silently skip requirements or invent results. Stop before the next chunk.

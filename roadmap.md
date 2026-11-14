# Roadmap

- [x] Correct pack catalog loading, paid purchase persistence, session-level fulfillment idempotency, and hosted debit/refund schema.
- [x] Remove run-start charges; preserve receipt-only debits and bounded reconciliation.
- [x] Harden the shared manual-submit denial and preserve candidate handoffs.
- [x] Verify signed-in credits → checkout in the preview: unverified return is not payment proof; missing gateway shows an explicit unavailable state.
- [ ] Prove Stripe test checkout/webhook → purchase → credits → receipt debit. Blocked: reachable Go gateway and Stripe test configuration.
- [ ] Build and validate the complete local Docker stack. Blocked: Docker runtime and local environment configuration are unavailable.
- [ ] Run full Go/Python service suites. Billing tests pass via temporary Go runtime; API compilation is blocked by existing missing Profile.TargetRole/TargetSeniority/TargetGeography fields; Python pytest is unavailable.
- [ ] Prove signup → job search → selection → preparation → human submit → verified ATS receipt → dashboard. Blocked: running services, real job input, and candidate-controlled submission/evidence.
- [x] Document the community edition boundary and expand staged-path exclusions.
- [ ] Package and compile an independently reviewed community source bundle. Blocked: exclusions remove dependencies from the current monorepo; no runnable public edition is certified.
- [x] Record completed work and reusable lessons in lessons.md.

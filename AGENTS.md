# Architecture rules

- Fulfill credit packs by claiming the payment session and writing purchase, balance, and ledger in one transaction. Why: distinct webhook events must not double-credit one payment.
- Charge submission credits only after owner-bound ATS receipt verification, never during run preparation. Why: failed or unverified preparation must remain free.
- Treat checkout return parameters as navigation hints, not proof of payment. Why: only a matching paid server record confirms fulfillment.
- Community exports require reviewed allowlisted source and staged artifact inspection; exclusions alone do not certify a runnable release. Why: internal files and removed dependencies can leak or break bundles.
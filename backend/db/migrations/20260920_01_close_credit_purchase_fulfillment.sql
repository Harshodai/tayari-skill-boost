-- Keep paid pack fulfillment, purchase history, and debit/refund idempotency aligned.
CREATE TABLE IF NOT EXISTS public.stripe_webhook_events (
    event_id TEXT PRIMARY KEY,
    event_type TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

GRANT SELECT, INSERT ON public.stripe_webhook_events TO service_role;
REVOKE ALL ON public.stripe_webhook_events FROM anon, authenticated;

ALTER TABLE public.stripe_webhook_events ENABLE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS stripe_webhook_events_deny_client ON public.stripe_webhook_events;
CREATE POLICY stripe_webhook_events_deny_client
    ON public.stripe_webhook_events
    FOR ALL TO authenticated, anon
    USING (false)
    WITH CHECK (false);

CREATE UNIQUE INDEX IF NOT EXISTS uq_credit_purchases_provider_reference
    ON public.credit_purchases (provider, provider_reference)
    WHERE provider_reference IS NOT NULL;

DROP INDEX IF EXISTS public.uq_credit_ledger_user_reference;
CREATE UNIQUE INDEX IF NOT EXISTS uq_credit_ledger_user_reference_type
    ON public.credit_ledger (user_id, reference_id, type)
    WHERE reference_id IS NOT NULL;
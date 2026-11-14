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

CREATE TABLE IF NOT EXISTS public.credit_purchases (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    pack_id TEXT NOT NULL,
    pack_name TEXT NOT NULL,
    credits INTEGER NOT NULL CHECK (credits > 0),
    amount_cents INTEGER NOT NULL CHECK (amount_cents >= 0),
    currency TEXT NOT NULL DEFAULT 'usd',
    provider TEXT NOT NULL DEFAULT 'stripe',
    provider_reference TEXT,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','paid','failed','refunded')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
GRANT SELECT ON public.credit_purchases TO authenticated;
GRANT ALL ON public.credit_purchases TO service_role;
REVOKE ALL ON public.credit_purchases FROM anon;
ALTER TABLE public.credit_purchases ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS credit_purchases_select_own ON public.credit_purchases;
CREATE POLICY credit_purchases_select_own ON public.credit_purchases
    FOR SELECT TO authenticated USING (auth.uid() = user_id);

CREATE UNIQUE INDEX IF NOT EXISTS uq_credit_purchases_provider_reference
    ON public.credit_purchases (provider, provider_reference)
    WHERE provider_reference IS NOT NULL;

DROP INDEX IF EXISTS public.uq_credit_ledger_user_reference;
CREATE UNIQUE INDEX IF NOT EXISTS uq_credit_ledger_user_reference_type
    ON public.credit_ledger (user_id, reference_id, type)
    WHERE reference_id IS NOT NULL;
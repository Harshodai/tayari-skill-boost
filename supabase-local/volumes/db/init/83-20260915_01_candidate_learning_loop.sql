-- Candidate learning loop: durable experiments, activation events, and evidence receipts.
CREATE TABLE IF NOT EXISTS public.career_experiments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    hypothesis TEXT NOT NULL,
    target_role TEXT,
    signal TEXT,
    action_taken TEXT,
    result TEXT,
    decision TEXT,
    status TEXT NOT NULL DEFAULT 'planned'
        CHECK (status IN ('planned', 'running', 'completed', 'abandoned')),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_career_experiments_user_updated
    ON public.career_experiments(user_id, updated_at DESC);
ALTER TABLE public.career_experiments ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS career_experiments_owner ON public.career_experiments;
CREATE POLICY career_experiments_owner ON public.career_experiments
    FOR ALL USING (auth.uid() = user_id) WITH CHECK (auth.uid() = user_id);
GRANT SELECT, INSERT, UPDATE, DELETE ON public.career_experiments TO authenticated;
GRANT ALL ON public.career_experiments TO service_role;

CREATE TABLE IF NOT EXISTS public.activation_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    event_name TEXT NOT NULL,
    session_id TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, id)
);
CREATE INDEX IF NOT EXISTS idx_activation_events_user_occurred
    ON public.activation_events(user_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_activation_events_name_occurred
    ON public.activation_events(event_name, occurred_at DESC);
ALTER TABLE public.activation_events ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS activation_events_owner ON public.activation_events;
CREATE POLICY activation_events_owner ON public.activation_events
    FOR ALL USING (auth.uid() = user_id) WITH CHECK (auth.uid() = user_id);
GRANT SELECT, INSERT ON public.activation_events TO authenticated;
GRANT ALL ON public.activation_events TO service_role;

CREATE TABLE IF NOT EXISTS public.generation_receipts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    artifact_type TEXT NOT NULL CHECK (artifact_type IN ('resume', 'cover_letter')),
    artifact_id TEXT,
    target_role TEXT,
    company_name TEXT,
    requirements JSONB NOT NULL DEFAULT '[]'::jsonb,
    evidence JSONB NOT NULL DEFAULT '[]'::jsonb,
    gaps JSONB NOT NULL DEFAULT '[]'::jsonb,
    verification_status TEXT NOT NULL DEFAULT 'needs_review'
        CHECK (verification_status IN ('needs_review', 'verified', 'rejected')),
    user_confirmed BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_generation_receipts_user_created
    ON public.generation_receipts(user_id, created_at DESC);
ALTER TABLE public.generation_receipts ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS generation_receipts_owner ON public.generation_receipts;
CREATE POLICY generation_receipts_owner ON public.generation_receipts
    FOR ALL USING (auth.uid() = user_id) WITH CHECK (auth.uid() = user_id);
GRANT SELECT, INSERT, UPDATE ON public.generation_receipts TO authenticated;
GRANT ALL ON public.generation_receipts TO service_role;

ALTER TABLE public.profiles ADD COLUMN IF NOT EXISTS full_name TEXT;
ALTER TABLE public.profiles ADD COLUMN IF NOT EXISTS email TEXT;
ALTER TABLE public.profiles ADD COLUMN IF NOT EXISTS headline TEXT;
ALTER TABLE public.profiles ADD COLUMN IF NOT EXISTS summary TEXT;
ALTER TABLE public.profiles ADD COLUMN IF NOT EXISTS target_role TEXT;
ALTER TABLE public.profiles ADD COLUMN IF NOT EXISTS target_seniority TEXT;
ALTER TABLE public.profiles ADD COLUMN IF NOT EXISTS target_geography TEXT;
CREATE INDEX IF NOT EXISTS idx_profiles_target_role ON public.profiles(target_role);

COMMENT ON TABLE public.career_experiments IS 'Candidate-owned build-measure-learn experiments.';
COMMENT ON TABLE public.activation_events IS 'Privacy-scoped product activation events, never raw job descriptions or resume text.';
COMMENT ON TABLE public.generation_receipts IS 'Evidence and verification receipts for generated candidate materials.';

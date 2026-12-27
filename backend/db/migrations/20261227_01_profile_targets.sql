-- The profile handlers read and write these three columns, but no migration added them.
ALTER TABLE public.profiles
    ADD COLUMN IF NOT EXISTS target_role TEXT,
    ADD COLUMN IF NOT EXISTS target_seniority TEXT,
    ADD COLUMN IF NOT EXISTS target_geography TEXT;

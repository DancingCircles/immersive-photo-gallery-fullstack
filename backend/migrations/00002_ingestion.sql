CREATE TABLE IF NOT EXISTS source_items (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    provider TEXT NOT NULL,
    external_id TEXT NOT NULL,
    source_url TEXT NOT NULL,
    media_url TEXT NOT NULL,
    creator_name TEXT NOT NULL,
    license_name TEXT NOT NULL,
    license_url TEXT NOT NULL,
    license_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    state TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'processing', 'completed', 'rejected', 'failed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, external_id)
);

CREATE TABLE IF NOT EXISTS ingestion_jobs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    source_item_id UUID NOT NULL REFERENCES source_items(id) ON DELETE RESTRICT,
    state TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'claimed', 'completed', 'rejected', 'failed')),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 3),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_owner TEXT,
    lease_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (source_item_id)
);

CREATE TABLE IF NOT EXISTS rejection_records (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    source_item_id UUID NOT NULL REFERENCES source_items(id) ON DELETE RESTRICT,
    state TEXT NOT NULL DEFAULT 'rejected' CHECK (state = 'rejected'),
    reason_code TEXT NOT NULL,
    attempt_count INTEGER NOT NULL CHECK (attempt_count BETWEEN 0 AND 3),
    diagnostic JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE work_assets ADD COLUMN IF NOT EXISTS source_item_id UUID REFERENCES source_items(id) ON DELETE RESTRICT;
ALTER TABLE work_assets ADD COLUMN IF NOT EXISTS object_key TEXT;
ALTER TABLE work_assets ADD COLUMN IF NOT EXISTS sha256 TEXT;
ALTER TABLE work_assets ADD COLUMN IF NOT EXISTS perceptual_hash TEXT;
ALTER TABLE work_assets ADD COLUMN IF NOT EXISTS byte_size BIGINT CHECK (byte_size > 0);
ALTER TABLE work_assets ADD COLUMN IF NOT EXISTS processing_version TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS ingestion_jobs_claimable_idx ON ingestion_jobs (next_attempt_at, id) WHERE state = 'queued';
CREATE UNIQUE INDEX IF NOT EXISTS work_assets_sha256_idx ON work_assets (sha256) WHERE sha256 IS NOT NULL;

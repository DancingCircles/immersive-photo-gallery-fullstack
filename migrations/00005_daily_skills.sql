-- Daily collection batches and independent enrichment skills.  A work is
-- public only after both skill jobs have succeeded.
CREATE TABLE IF NOT EXISTS ingestion_batches (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    batch_date DATE NOT NULL UNIQUE,
    theme TEXT NOT NULL,
    target_count INTEGER NOT NULL DEFAULT 20 CHECK (target_count BETWEEN 1 AND 100),
    candidate_limit INTEGER NOT NULL DEFAULT 120 CHECK (candidate_limit BETWEEN 1 AND 500),
    state TEXT NOT NULL DEFAULT 'collecting' CHECK (state IN ('collecting','processing','ready','incomplete')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS daily_batch_items (
    batch_id UUID NOT NULL REFERENCES ingestion_batches(id) ON DELETE RESTRICT,
    source_item_id UUID NOT NULL REFERENCES source_items(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (batch_id, source_item_id)
);

ALTER TABLE works ADD COLUMN IF NOT EXISTS ingestion_batch_id UUID REFERENCES ingestion_batches(id) ON DELETE RESTRICT;
CREATE INDEX IF NOT EXISTS works_ingestion_batch_idx ON works (ingestion_batch_id, status, created_at);

CREATE TABLE IF NOT EXISTS work_enrichment_jobs (
    work_id UUID NOT NULL REFERENCES works(id) ON DELETE RESTRICT,
    skill TEXT NOT NULL CHECK (skill IN ('aesthetic-scoring','ai-interpretation')),
    state TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','claimed','succeeded','failed')),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 5),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_owner TEXT,
    lease_until TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (work_id, skill)
);
CREATE INDEX IF NOT EXISTS work_enrichment_jobs_claimable_idx ON work_enrichment_jobs (next_attempt_at, work_id) WHERE state='queued';

CREATE TABLE IF NOT EXISTS work_interpretations (
    work_id UUID PRIMARY KEY REFERENCES works(id) ON DELETE RESTRICT,
    content TEXT NOT NULL CHECK (char_length(content) BETWEEN 140 AND 260),
    prompt_version TEXT NOT NULL,
    provider TEXT NOT NULL,
    model_version TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Preserve already-visible analysis copy until the lower-priority backfill
-- replaces it with the separated interpretation skill.
INSERT INTO work_interpretations (work_id,content,prompt_version,provider,model_version)
SELECT work_id,summary,'legacy-exhibition-v1',provider,COALESCE(model_version,'')
FROM work_analyses
WHERE char_length(summary) BETWEEN 140 AND 260
ON CONFLICT (work_id) DO NOTHING;

-- Existing work is backfilled at the same low-priority queue as new work.
INSERT INTO work_enrichment_jobs (work_id,skill)
SELECT id,'aesthetic-scoring' FROM works
ON CONFLICT (work_id,skill) DO NOTHING;
INSERT INTO work_enrichment_jobs (work_id,skill)
SELECT id,'ai-interpretation' FROM works
ON CONFLICT (work_id,skill) DO NOTHING;

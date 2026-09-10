ALTER TABLE work_analyses ADD COLUMN IF NOT EXISTS ocr_text TEXT NOT NULL DEFAULT '';
ALTER TABLE work_analyses ADD COLUMN IF NOT EXISTS rubric JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE TABLE IF NOT EXISTS work_analysis_failures (
    work_id UUID PRIMARY KEY REFERENCES works(id) ON DELETE RESTRICT,
    last_error TEXT NOT NULL,
    failed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS work_analysis_failures_retry_idx ON work_analysis_failures (next_attempt_at);
CREATE INDEX IF NOT EXISTS work_analyses_score_idx ON work_analyses (quality_score DESC, work_id);

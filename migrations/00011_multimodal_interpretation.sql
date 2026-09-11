-- The interpretation skill now reads the original image directly and stores
-- reusable generation prompts alongside the professional editorial reading.
ALTER TABLE work_interpretations
    ADD COLUMN IF NOT EXISTS prompt_zh TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS prompt_en TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS negative_prompt TEXT NOT NULL DEFAULT '';

-- Existing works need one multimodal interpretation pass so their copy and
-- prompts are generated under the same contract as new works.
UPDATE work_enrichment_jobs
SET state='queued',
    attempt_count=0,
    next_attempt_at=now(),
    lease_owner=NULL,
    lease_until=NULL,
    last_error='',
    updated_at=now()
WHERE skill='ai-interpretation';

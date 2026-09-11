-- Keep the source language intact in works while storing a Chinese display
-- translation produced by the existing editorial interpretation skill.
ALTER TABLE work_interpretations
    ADD COLUMN IF NOT EXISTS localized_title TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS localized_description TEXT NOT NULL DEFAULT '';

-- Existing published works need one text-only interpretation refresh so the
-- public detail view can receive Chinese title and source-description copy.
UPDATE work_enrichment_jobs job
SET state='queued',
    attempt_count=0,
    next_attempt_at=now(),
    lease_owner=NULL,
    lease_until=NULL,
    last_error='',
    updated_at=now()
FROM work_interpretations interpretation
WHERE job.work_id=interpretation.work_id
  AND job.skill='ai-interpretation'
  AND job.state='succeeded'
  AND (interpretation.localized_title='' OR interpretation.localized_description='');

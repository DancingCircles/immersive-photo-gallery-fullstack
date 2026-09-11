-- Search documents keep public retrieval concerns separate from the work read model.
-- The optional vector is intentionally unconstrained until an embedding provider
-- is configured; lexical search remains the safe fallback.
CREATE TABLE IF NOT EXISTS work_search_documents (
    work_id UUID PRIMARY KEY REFERENCES works(id) ON DELETE CASCADE,
    search_text TEXT NOT NULL DEFAULT '',
    embedding vector,
    embedding_model TEXT NOT NULL DEFAULT '',
    indexed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS work_search_documents_text_trgm_idx
    ON work_search_documents USING GIN (search_text gin_trgm_ops);
CREATE INDEX IF NOT EXISTS work_search_documents_text_fts_idx
    ON work_search_documents USING GIN (to_tsvector('simple', search_text));

INSERT INTO work_search_documents (work_id, search_text)
SELECT work.id,
       trim(concat_ws(' ', work.title, work.description, work.photographer_name,
           COALESCE(analysis.summary, ''), COALESCE(analysis.tags::text, '')))
FROM works work
LEFT JOIN work_analyses analysis ON analysis.work_id = work.id
ON CONFLICT (work_id) DO NOTHING;

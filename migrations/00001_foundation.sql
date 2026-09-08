CREATE EXTENSION IF NOT EXISTS "pg_trgm";
CREATE EXTENSION IF NOT EXISTS "vector";
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE TABLE IF NOT EXISTS works (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    public_id TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'retired', 'rejected')),
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    photographer_name TEXT NOT NULL,
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (char_length(public_id) BETWEEN 1 AND 160)
);

CREATE TABLE IF NOT EXISTS work_assets (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    work_id UUID NOT NULL REFERENCES works(id) ON DELETE RESTRICT,
    kind TEXT NOT NULL CHECK (kind IN ('original', 'display', 'thumbnail')),
    url TEXT NOT NULL,
    width INTEGER NOT NULL CHECK (width > 0),
    height INTEGER NOT NULL CHECK (height > 0),
    format TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (work_id, kind)
);

CREATE TABLE IF NOT EXISTS work_attributions (
    work_id UUID PRIMARY KEY REFERENCES works(id) ON DELETE RESTRICT,
    creator_name TEXT NOT NULL,
    creator_url TEXT NOT NULL DEFAULT '',
    source_url TEXT NOT NULL,
    license_name TEXT NOT NULL,
    license_url TEXT NOT NULL,
    license_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS work_analyses (
    work_id UUID PRIMARY KEY REFERENCES works(id) ON DELETE RESTRICT,
    quality_score NUMERIC(5,2) NOT NULL CHECK (quality_score BETWEEN 0 AND 100),
    confidence NUMERIC(4,3) NOT NULL CHECK (confidence BETWEEN 0 AND 1),
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    summary TEXT NOT NULL DEFAULT '',
    rubric_version TEXT NOT NULL,
    provider TEXT NOT NULL DEFAULT '',
    model_version TEXT NOT NULL DEFAULT '',
    raw_response JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS tags (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    group_name TEXT NOT NULL CHECK (group_name IN ('subject', 'composition', 'color', 'light', 'orientation')),
    slug TEXT NOT NULL,
    label TEXT NOT NULL,
    UNIQUE (group_name, slug)
);

CREATE TABLE IF NOT EXISTS work_tags (
    work_id UUID NOT NULL REFERENCES works(id) ON DELETE RESTRICT,
    tag_id UUID NOT NULL REFERENCES tags(id) ON DELETE RESTRICT,
    PRIMARY KEY (work_id, tag_id)
);

CREATE TABLE IF NOT EXISTS recommendations (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    recommendation_date DATE NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS recommendation_items (
    recommendation_id UUID NOT NULL REFERENCES recommendations(id) ON DELETE RESTRICT,
    work_id UUID NOT NULL REFERENCES works(id) ON DELETE RESTRICT,
    position SMALLINT NOT NULL CHECK (position BETWEEN 1 AND 12),
    reason TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (recommendation_id, position),
    UNIQUE (recommendation_id, work_id)
);

CREATE INDEX IF NOT EXISTS works_published_order_idx ON works (published_at DESC, public_id DESC) WHERE status = 'published';
CREATE INDEX IF NOT EXISTS works_title_trgm_idx ON works USING GIN (title gin_trgm_ops);
CREATE INDEX IF NOT EXISTS tags_group_slug_idx ON tags (group_name, slug);
CREATE INDEX IF NOT EXISTS work_tags_tag_idx ON work_tags (tag_id, work_id);
CREATE INDEX IF NOT EXISTS recommendations_current_idx ON recommendations (published_at DESC) WHERE status = 'published';

ALTER TABLE recommendations
    ADD COLUMN IF NOT EXISTS generation_version INTEGER NOT NULL DEFAULT 1
    CHECK (generation_version >= 1);

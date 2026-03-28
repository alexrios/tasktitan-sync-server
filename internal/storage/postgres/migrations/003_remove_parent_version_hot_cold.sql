-- Remove parent_version_id column (UUIDv7 provides natural ordering)
-- and add optimized indexes for range queries

-- Drop the parent_version_id index first
DROP INDEX IF EXISTS versions_by_parent;

-- Remove parent_version_id column (no longer needed with UUIDv7 ordering)
ALTER TABLE versions DROP COLUMN IF EXISTS parent_version_id;

---- create above / drop below ----

-- Rollback: Restore parent_version_id column
ALTER TABLE versions ADD COLUMN parent_version_id UUID;
CREATE INDEX versions_by_parent ON versions (parent_version_id);

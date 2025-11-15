-- Add optimized indexes for UUIDv7-based range queries
-- These indexes leverage UUIDv7's natural chronological ordering for efficient range scans

-- Create composite index for efficient range queries on versions by client_id and version_id
-- This index is optimized for queries like:
-- SELECT * FROM versions WHERE client_id = ? AND version_id > ? ORDER BY version_id
-- The natural ordering of UUIDv7 ensures sequential access patterns and better cache locality
CREATE INDEX IF NOT EXISTS idx_versions_client_version ON versions (client_id, version_id);

-- Optional: Create index for time-based queries if needed in the future
-- This would support queries filtering by version timestamp ranges
-- Uncomment if implementing time-based sync features:
-- CREATE INDEX IF NOT EXISTS idx_versions_client_version_desc ON versions (client_id, version_id DESC);

---- create above / drop below ----

-- Rollback: Remove the new indexes
DROP INDEX IF EXISTS idx_versions_client_version;
-- DROP INDEX IF EXISTS idx_versions_client_version_desc;
-- Remove parent_version_id and implement hot/cold data separation
-- This is a breaking change that relies on UUIDv7 natural ordering

-- Create hot table for recent versions (optimized for writes)
CREATE TABLE versions_hot (
    client_id UUID NOT NULL,
    version_id UUID NOT NULL,
    history_segment BYTEA,
    created_at TIMESTAMP DEFAULT NOW(),
    CONSTRAINT versions_hot_pkey PRIMARY KEY (client_id, version_id),
    CONSTRAINT versions_hot_client_fk FOREIGN KEY(client_id)
        REFERENCES clients (client_id) ON DELETE CASCADE
) WITH (fillfactor = 90);  -- Leave room for HOT updates

-- Create cold table for older versions (optimized for storage)
CREATE TABLE versions_cold (
    client_id UUID NOT NULL,
    version_id UUID NOT NULL,
    history_segment BYTEA,
    created_at TIMESTAMP,
    CONSTRAINT versions_cold_pkey PRIMARY KEY (client_id, version_id),
    CONSTRAINT versions_cold_client_fk FOREIGN KEY(client_id)
        REFERENCES clients (client_id) ON DELETE CASCADE
);

-- Enable compression on cold table
ALTER TABLE versions_cold ALTER COLUMN history_segment SET STORAGE EXTERNAL;
ALTER TABLE versions_cold ALTER COLUMN history_segment SET COMPRESSION lz4;

-- Migrate existing data to hot table (keep all data in hot initially)
INSERT INTO versions_hot (client_id, version_id, history_segment)
SELECT client_id, version_id, history_segment
FROM versions;

-- Create optimized indexes using UUIDv7 ordering
CREATE INDEX idx_versions_hot_client_version ON versions_hot (client_id, version_id);
CREATE INDEX idx_versions_cold_client_version ON versions_cold (client_id, version_id);

-- BRIN indexes for efficient range scans on UUIDv7
CREATE INDEX idx_versions_hot_brin ON versions_hot USING BRIN (version_id);
CREATE INDEX idx_versions_cold_brin ON versions_cold USING BRIN (version_id);

-- Create view for transparent access to both tables
CREATE OR REPLACE VIEW versions_all AS
    SELECT client_id, version_id, history_segment FROM versions_hot
    UNION ALL
    SELECT client_id, version_id, history_segment FROM versions_cold;

-- Drop the old versions table and its indexes
DROP INDEX IF EXISTS versions_by_parent;
DROP INDEX IF EXISTS idx_versions_client_version;
DROP TABLE versions;

-- Rename view to versions for compatibility
ALTER VIEW versions_all RENAME TO versions;

---- create above / drop below ----

-- Rollback: Restore original schema
DROP VIEW IF EXISTS versions;
DROP VIEW IF EXISTS versions_all;

-- Recreate original table
CREATE TABLE versions (
    client_id UUID NOT NULL,
    version_id UUID NOT NULL,
    parent_version_id UUID,
    history_segment BYTEA,
    CONSTRAINT versions_pkey PRIMARY KEY (client_id, version_id),
    CONSTRAINT versions_client_fk FOREIGN KEY(client_id)
        REFERENCES clients (client_id) ON DELETE CASCADE
);

-- Restore data from hot and cold tables
INSERT INTO versions (client_id, version_id, history_segment)
SELECT client_id, version_id, history_segment FROM versions_hot
UNION ALL
SELECT client_id, version_id, history_segment FROM versions_cold;

-- Recreate original indexes
CREATE INDEX versions_by_parent ON versions (parent_version_id);
CREATE INDEX idx_versions_client_version ON versions (client_id, version_id);

-- Drop hot and cold tables
DROP TABLE IF EXISTS versions_hot;
DROP TABLE IF EXISTS versions_cold;
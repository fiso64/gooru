DROP TRIGGER IF EXISTS sort_kind_metadata_delete;
DROP TRIGGER IF EXISTS sort_kind_metadata_update;
DROP TRIGGER IF EXISTS sort_kind_metadata_insert;
DROP TRIGGER IF EXISTS sort_kind_location_identity_update;
DROP TRIGGER IF EXISTS sort_kind_location_insert;
DROP INDEX IF EXISTS idx_locations_kind_key_desc;
DROP INDEX IF EXISTS idx_locations_kind_key_asc;
ALTER TABLE locations DROP COLUMN sort_kind;

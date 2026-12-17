-- Materialize each location's lowercased media kind so "sort by kind" can use
-- an index. The kind is derived from the extension and the content's media
-- metadata (another table), so no expression index can cover it; without this
-- column every kind-sorted listing or viewer step scans and sorts the whole
-- library. The derivation must stay identical to fileKindExpression() in Go
-- and to the kind_counts triggers.
ALTER TABLE locations ADD COLUMN sort_kind TEXT NOT NULL DEFAULT 'other';

UPDATE locations
SET sort_kind = lower(CASE
    WHEN lower(extension) = '.cbz' THEN 'comic'
    ELSE coalesce(
        (SELECT media_kind FROM media_metadata WHERE content_hash = locations.content_hash),
        CASE
            WHEN lower(extension) = '.gif' THEN 'gif'
            WHEN lower(extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
            WHEN lower(extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
            ELSE 'other'
        END
    )
END);

-- One unique ordering key per direction (listings break ties by id ASC in
-- both), so keyset cursors seek exactly even deep inside a huge tie group.
-- These expressions must match kindAscKey/kindDescKey in
-- internal/database/kind_sort.go.
CREATE INDEX idx_locations_kind_key_asc
ON locations(sort_kind || char(1) || printf('%020d', id));

CREATE INDEX idx_locations_kind_key_desc
ON locations(sort_kind || char(1) || printf('%020d', 9223372036854775807 - id));

CREATE TRIGGER sort_kind_location_insert
AFTER INSERT ON locations
BEGIN
    UPDATE locations
    SET sort_kind = lower(CASE
        WHEN lower(NEW.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = NEW.content_hash),
            CASE
                WHEN lower(NEW.extension) = '.gif' THEN 'gif'
                WHEN lower(NEW.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
                WHEN lower(NEW.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
                ELSE 'other'
            END
        )
    END)
    WHERE id = NEW.id;
END;

CREATE TRIGGER sort_kind_location_identity_update
AFTER UPDATE OF content_hash, extension ON locations
WHEN OLD.content_hash IS NOT NEW.content_hash OR OLD.extension IS NOT NEW.extension
BEGIN
    UPDATE locations
    SET sort_kind = lower(CASE
        WHEN lower(NEW.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = NEW.content_hash),
            CASE
                WHEN lower(NEW.extension) = '.gif' THEN 'gif'
                WHEN lower(NEW.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
                WHEN lower(NEW.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
                ELSE 'other'
            END
        )
    END)
    WHERE id = NEW.id;
END;

-- Comics are classified by extension alone, so metadata never changes them.
CREATE TRIGGER sort_kind_metadata_insert
AFTER INSERT ON media_metadata
BEGIN
    UPDATE locations
    SET sort_kind = lower(NEW.media_kind)
    WHERE content_hash = NEW.content_hash AND lower(extension) <> '.cbz';
END;

CREATE TRIGGER sort_kind_metadata_update
AFTER UPDATE OF media_kind ON media_metadata
WHEN OLD.media_kind IS NOT NEW.media_kind
BEGIN
    UPDATE locations
    SET sort_kind = lower(NEW.media_kind)
    WHERE content_hash = NEW.content_hash AND lower(extension) <> '.cbz';
END;

CREATE TRIGGER sort_kind_metadata_delete
AFTER DELETE ON media_metadata
BEGIN
    UPDATE locations
    SET sort_kind = CASE
        WHEN lower(extension) = '.gif' THEN 'gif'
        WHEN lower(extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        ELSE 'other'
    END
    WHERE content_hash = OLD.content_hash AND lower(extension) <> '.cbz';
END;

-- Give text files a media kind of their own; they used to be `other`.
-- Every trigger that derives a kind from the extension is recreated with the
-- text extensions added. The derivation must stay identical to
-- fileKindExpression() in Go.
DROP TRIGGER kind_counts_location_insert;
DROP TRIGGER kind_counts_location_delete;
DROP TRIGGER kind_counts_location_identity_update;
DROP TRIGGER kind_counts_metadata_insert;
DROP TRIGGER kind_counts_metadata_delete;
DROP TRIGGER tag_kind_counts_content_tag_insert;
DROP TRIGGER tag_kind_counts_content_tag_delete;
DROP TRIGGER tag_kind_counts_location_insert;
DROP TRIGGER tag_kind_counts_location_delete;
DROP TRIGGER tag_kind_counts_location_identity_update;
DROP TRIGGER tag_kind_counts_metadata_insert;
DROP TRIGGER tag_kind_counts_metadata_delete;
DROP TRIGGER tag_key_kind_counts_content_tag_insert;
DROP TRIGGER tag_key_kind_counts_content_tag_delete;
DROP TRIGGER tag_key_kind_counts_location_insert;
DROP TRIGGER tag_key_kind_counts_location_delete;
DROP TRIGGER tag_key_kind_counts_location_identity_update;
DROP TRIGGER tag_key_kind_counts_metadata_insert;
DROP TRIGGER tag_key_kind_counts_metadata_delete;
DROP TRIGGER rebuild_tag_key_summaries_on_tag_rename;
DROP TRIGGER sort_kind_location_insert;
DROP TRIGGER sort_kind_location_identity_update;
DROP TRIGGER sort_kind_metadata_delete;

-- The metadata update triggers are still in place. Without these they read all
-- counts again for each converted file.
CREATE INDEX idx_046_tag_kind_counts_empty ON tag_kind_counts(files_count) WHERE files_count <= 0;
CREATE INDEX idx_046_tag_key_kind_counts_empty ON tag_key_kind_counts(files_count) WHERE files_count <= 0;

UPDATE media_metadata SET media_kind = 'text'
WHERE lower(media_kind) = 'other' AND (
    mime_type LIKE 'text/%' OR mime_type LIKE '%+json%' OR mime_type LIKE '%+xml%'
    OR mime_type LIKE 'application/json%' OR mime_type LIKE 'application/xml%'
    OR mime_type LIKE 'application/yaml%' OR mime_type LIKE 'application/x-yaml%'
    OR mime_type LIKE 'application/toml%' OR mime_type LIKE 'application/javascript%'
    OR mime_type LIKE 'application/x-javascript%' OR mime_type LIKE 'application/ecmascript%'
);

DROP INDEX idx_046_tag_kind_counts_empty;
DROP INDEX idx_046_tag_key_kind_counts_empty;

UPDATE locations SET sort_kind = 'text'
WHERE lower(extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js')
  AND NOT EXISTS (SELECT 1 FROM media_metadata mm WHERE mm.content_hash = locations.content_hash);

DELETE FROM kind_counts;
INSERT INTO kind_counts (kind, files_count)
SELECT CASE
        WHEN lower(l.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = l.content_hash),
            CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, COUNT(*) FROM locations l GROUP BY 1;

DELETE FROM tag_kind_counts;
INSERT INTO tag_kind_counts (tag_id, kind, files_count)
SELECT ct.tag_id, CASE
        WHEN lower(l.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = l.content_hash),
            CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, COUNT(*)
FROM content_tags ct JOIN locations l ON l.content_hash = ct.content_hash
GROUP BY ct.tag_id, 2;

DELETE FROM tag_key_kind_counts;
INSERT INTO tag_key_kind_counts (key, kind, files_count)
SELECT tagged.key, CASE
        WHEN lower(l.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = l.content_hash),
            CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, COUNT(*)
FROM (
    SELECT DISTINCT ct.content_hash, t.key
    FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
) tagged
JOIN locations l ON l.content_hash = tagged.content_hash
GROUP BY tagged.key, 2;

CREATE TRIGGER kind_counts_location_insert
AFTER INSERT ON locations
BEGIN
    INSERT INTO kind_counts (kind, files_count)
    VALUES (CASE
        WHEN lower(NEW.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = NEW.content_hash),
            CASE
        WHEN lower(NEW.extension) = '.gif' THEN 'gif'
        WHEN lower(NEW.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(NEW.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(NEW.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, 1)
    ON CONFLICT(kind) DO UPDATE SET files_count = files_count + 1;
END;

CREATE TRIGGER kind_counts_location_delete
BEFORE DELETE ON locations
BEGIN
    UPDATE kind_counts SET files_count = files_count - 1
    WHERE kind = CASE
        WHEN lower(OLD.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = OLD.content_hash),
            CASE
        WHEN lower(OLD.extension) = '.gif' THEN 'gif'
        WHEN lower(OLD.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(OLD.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(OLD.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END;
    DELETE FROM kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER kind_counts_location_identity_update
AFTER UPDATE OF content_hash, extension ON locations
WHEN OLD.content_hash IS NOT NEW.content_hash OR OLD.extension IS NOT NEW.extension
BEGIN
    UPDATE kind_counts SET files_count = files_count - 1
    WHERE kind = CASE
        WHEN lower(OLD.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = OLD.content_hash),
            CASE
        WHEN lower(OLD.extension) = '.gif' THEN 'gif'
        WHEN lower(OLD.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(OLD.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(OLD.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END;
    INSERT INTO kind_counts (kind, files_count)
    VALUES (CASE
        WHEN lower(NEW.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = NEW.content_hash),
            CASE
        WHEN lower(NEW.extension) = '.gif' THEN 'gif'
        WHEN lower(NEW.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(NEW.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(NEW.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, 1)
    ON CONFLICT(kind) DO UPDATE SET files_count = files_count + 1;
    DELETE FROM kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER kind_counts_metadata_insert
AFTER INSERT ON media_metadata
BEGIN
    UPDATE kind_counts
    SET files_count = files_count - (
        SELECT COUNT(*) FROM locations l
        WHERE l.content_hash = NEW.content_hash
          AND lower(l.extension) <> '.cbz'
          AND CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END = kind_counts.kind
    )
    WHERE EXISTS (
        SELECT 1 FROM locations l
        WHERE l.content_hash = NEW.content_hash
          AND lower(l.extension) <> '.cbz'
          AND CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END = kind_counts.kind
    );
    INSERT INTO kind_counts (kind, files_count)
    SELECT NEW.media_kind, COUNT(*) FROM locations l
    WHERE l.content_hash = NEW.content_hash AND lower(l.extension) <> '.cbz'
    HAVING COUNT(*) > 0
    ON CONFLICT(kind) DO UPDATE SET files_count = files_count + excluded.files_count;
    DELETE FROM kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER kind_counts_metadata_delete
AFTER DELETE ON media_metadata
BEGIN
    UPDATE kind_counts SET files_count = files_count - (
        SELECT COUNT(*) FROM locations l
        WHERE l.content_hash = OLD.content_hash AND lower(l.extension) <> '.cbz'
    ) WHERE kind = OLD.media_kind;
    INSERT INTO kind_counts (kind, files_count)
    SELECT CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END, COUNT(*) FROM locations l
    WHERE l.content_hash = OLD.content_hash AND lower(l.extension) <> '.cbz'
    GROUP BY 1
    ON CONFLICT(kind) DO UPDATE SET files_count = files_count + excluded.files_count;
    DELETE FROM kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_kind_counts_content_tag_insert
AFTER INSERT ON content_tags
BEGIN
    INSERT INTO tag_kind_counts (tag_id, kind, files_count)
    SELECT NEW.tag_id, CASE
        WHEN lower(l.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = l.content_hash),
            CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, COUNT(*)
    FROM locations l WHERE l.content_hash = NEW.content_hash
    GROUP BY 2
    ON CONFLICT(tag_id, kind) DO UPDATE SET files_count = files_count + excluded.files_count;
END;

CREATE TRIGGER tag_kind_counts_content_tag_delete
AFTER DELETE ON content_tags
BEGIN
    UPDATE tag_kind_counts
    SET files_count = files_count - (
        SELECT COUNT(*) FROM locations l
        WHERE l.content_hash = OLD.content_hash AND CASE
        WHEN lower(l.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = l.content_hash),
            CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END = tag_kind_counts.kind
    )
    WHERE tag_id = OLD.tag_id;
    DELETE FROM tag_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_kind_counts_location_insert
AFTER INSERT ON locations
BEGIN
    INSERT INTO tag_kind_counts (tag_id, kind, files_count)
    SELECT ct.tag_id, CASE
        WHEN lower(NEW.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = NEW.content_hash),
            CASE
        WHEN lower(NEW.extension) = '.gif' THEN 'gif'
        WHEN lower(NEW.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(NEW.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(NEW.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, 1
    FROM content_tags ct WHERE ct.content_hash = NEW.content_hash
    ON CONFLICT(tag_id, kind) DO UPDATE SET files_count = files_count + 1;
END;

CREATE TRIGGER tag_kind_counts_location_delete
BEFORE DELETE ON locations
BEGIN
    UPDATE tag_kind_counts SET files_count = files_count - 1
    WHERE tag_id IN (SELECT tag_id FROM content_tags WHERE content_hash = OLD.content_hash)
      AND kind = CASE
        WHEN lower(OLD.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = OLD.content_hash),
            CASE
        WHEN lower(OLD.extension) = '.gif' THEN 'gif'
        WHEN lower(OLD.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(OLD.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(OLD.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END;
    DELETE FROM tag_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_kind_counts_location_identity_update
AFTER UPDATE OF content_hash, extension ON locations
WHEN OLD.content_hash IS NOT NEW.content_hash OR OLD.extension IS NOT NEW.extension
BEGIN
    UPDATE tag_kind_counts SET files_count = files_count - 1
    WHERE tag_id IN (SELECT tag_id FROM content_tags WHERE content_hash = OLD.content_hash)
      AND kind = CASE
        WHEN lower(OLD.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = OLD.content_hash),
            CASE
        WHEN lower(OLD.extension) = '.gif' THEN 'gif'
        WHEN lower(OLD.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(OLD.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(OLD.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END;
    INSERT INTO tag_kind_counts (tag_id, kind, files_count)
    SELECT ct.tag_id, CASE
        WHEN lower(NEW.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = NEW.content_hash),
            CASE
        WHEN lower(NEW.extension) = '.gif' THEN 'gif'
        WHEN lower(NEW.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(NEW.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(NEW.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, 1
    FROM content_tags ct WHERE ct.content_hash = NEW.content_hash
    ON CONFLICT(tag_id, kind) DO UPDATE SET files_count = files_count + 1;
    DELETE FROM tag_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_kind_counts_metadata_insert
AFTER INSERT ON media_metadata
BEGIN
    UPDATE tag_kind_counts
    SET files_count = files_count - (
        SELECT COUNT(*) FROM locations l
        WHERE l.content_hash = NEW.content_hash
          AND lower(l.extension) <> '.cbz'
          AND CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END = tag_kind_counts.kind
    )
    WHERE tag_id IN (SELECT tag_id FROM content_tags WHERE content_hash = NEW.content_hash)
      AND EXISTS (
          SELECT 1 FROM locations l
          WHERE l.content_hash = NEW.content_hash
            AND lower(l.extension) <> '.cbz'
            AND CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END = tag_kind_counts.kind
      );
    INSERT INTO tag_kind_counts (tag_id, kind, files_count)
    SELECT ct.tag_id, NEW.media_kind, COUNT(l.id)
    FROM content_tags ct JOIN locations l ON l.content_hash = ct.content_hash
    WHERE ct.content_hash = NEW.content_hash AND lower(l.extension) <> '.cbz'
    GROUP BY ct.tag_id HAVING COUNT(l.id) > 0
    ON CONFLICT(tag_id, kind) DO UPDATE SET files_count = files_count + excluded.files_count;
    DELETE FROM tag_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_kind_counts_metadata_delete
AFTER DELETE ON media_metadata
BEGIN
    UPDATE tag_kind_counts
    SET files_count = files_count - (
        SELECT COUNT(*) FROM locations l
        WHERE l.content_hash = OLD.content_hash AND lower(l.extension) <> '.cbz'
    )
    WHERE tag_id IN (SELECT tag_id FROM content_tags WHERE content_hash = OLD.content_hash)
      AND kind = OLD.media_kind;
    INSERT INTO tag_kind_counts (tag_id, kind, files_count)
    SELECT ct.tag_id, CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END, COUNT(l.id)
    FROM content_tags ct JOIN locations l ON l.content_hash = ct.content_hash
    WHERE ct.content_hash = OLD.content_hash AND lower(l.extension) <> '.cbz'
    GROUP BY ct.tag_id, 2
    ON CONFLICT(tag_id, kind) DO UPDATE SET files_count = files_count + excluded.files_count;
    DELETE FROM tag_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_key_kind_counts_content_tag_insert
AFTER INSERT ON content_tags
WHEN (
    SELECT COUNT(*) FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
    WHERE ct.content_hash = NEW.content_hash
      AND t.key = (SELECT key FROM tags WHERE id = NEW.tag_id)
) = 1
BEGIN
    INSERT INTO tag_key_kind_counts (key, kind, files_count)
    SELECT (SELECT key FROM tags WHERE id = NEW.tag_id), CASE
        WHEN lower(l.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = l.content_hash),
            CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, COUNT(*)
    FROM locations l WHERE l.content_hash = NEW.content_hash
    GROUP BY 2
    ON CONFLICT(key, kind) DO UPDATE SET files_count = files_count + excluded.files_count;
END;

CREATE TRIGGER tag_key_kind_counts_content_tag_delete
AFTER DELETE ON content_tags
WHEN NOT EXISTS (
    SELECT 1 FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
    WHERE ct.content_hash = OLD.content_hash
      AND t.key = (SELECT key FROM tags WHERE id = OLD.tag_id)
)
BEGIN
    UPDATE tag_key_kind_counts
    SET files_count = files_count - (
        SELECT COUNT(*) FROM locations l
        WHERE l.content_hash = OLD.content_hash AND CASE
        WHEN lower(l.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = l.content_hash),
            CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END = tag_key_kind_counts.kind
    )
    WHERE key = (SELECT key FROM tags WHERE id = OLD.tag_id);
    DELETE FROM tag_key_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_key_kind_counts_location_insert
AFTER INSERT ON locations
BEGIN
    INSERT INTO tag_key_kind_counts (key, kind, files_count)
    SELECT DISTINCT t.key, CASE
        WHEN lower(NEW.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = NEW.content_hash),
            CASE
        WHEN lower(NEW.extension) = '.gif' THEN 'gif'
        WHEN lower(NEW.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(NEW.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(NEW.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, 1
    FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
    WHERE ct.content_hash = NEW.content_hash
    ON CONFLICT(key, kind) DO UPDATE SET files_count = files_count + 1;
END;

CREATE TRIGGER tag_key_kind_counts_location_delete
BEFORE DELETE ON locations
BEGIN
    UPDATE tag_key_kind_counts SET files_count = files_count - 1
    WHERE key IN (
        SELECT DISTINCT t.key FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
        WHERE ct.content_hash = OLD.content_hash
    ) AND kind = CASE
        WHEN lower(OLD.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = OLD.content_hash),
            CASE
        WHEN lower(OLD.extension) = '.gif' THEN 'gif'
        WHEN lower(OLD.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(OLD.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(OLD.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END;
    DELETE FROM tag_key_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_key_kind_counts_location_identity_update
AFTER UPDATE OF content_hash, extension ON locations
WHEN OLD.content_hash IS NOT NEW.content_hash OR OLD.extension IS NOT NEW.extension
BEGIN
    UPDATE tag_key_kind_counts SET files_count = files_count - 1
    WHERE key IN (
        SELECT DISTINCT t.key FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
        WHERE ct.content_hash = OLD.content_hash
    ) AND kind = CASE
        WHEN lower(OLD.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = OLD.content_hash),
            CASE
        WHEN lower(OLD.extension) = '.gif' THEN 'gif'
        WHEN lower(OLD.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(OLD.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(OLD.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END;
    INSERT INTO tag_key_kind_counts (key, kind, files_count)
    SELECT DISTINCT t.key, CASE
        WHEN lower(NEW.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = NEW.content_hash),
            CASE
        WHEN lower(NEW.extension) = '.gif' THEN 'gif'
        WHEN lower(NEW.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(NEW.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(NEW.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, 1
    FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
    WHERE ct.content_hash = NEW.content_hash
    ON CONFLICT(key, kind) DO UPDATE SET files_count = files_count + 1;
    DELETE FROM tag_key_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_key_kind_counts_metadata_insert
AFTER INSERT ON media_metadata
BEGIN
    UPDATE tag_key_kind_counts
    SET files_count = files_count - (
        SELECT COUNT(*) FROM locations l
        WHERE l.content_hash = NEW.content_hash
          AND lower(l.extension) <> '.cbz'
          AND CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END = tag_key_kind_counts.kind
    )
    WHERE key IN (
        SELECT DISTINCT t.key FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
        WHERE ct.content_hash = NEW.content_hash
    ) AND EXISTS (
        SELECT 1 FROM locations l
        WHERE l.content_hash = NEW.content_hash
          AND lower(l.extension) <> '.cbz'
          AND CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END = tag_key_kind_counts.kind
    );
    INSERT INTO tag_key_kind_counts (key, kind, files_count)
    SELECT tagged.key, NEW.media_kind, COUNT(l.id)
    FROM (
        SELECT DISTINCT t.key FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
        WHERE ct.content_hash = NEW.content_hash
    ) tagged
    JOIN locations l ON l.content_hash = NEW.content_hash
    WHERE lower(l.extension) <> '.cbz'
    GROUP BY tagged.key HAVING COUNT(l.id) > 0
    ON CONFLICT(key, kind) DO UPDATE SET files_count = files_count + excluded.files_count;
    DELETE FROM tag_key_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER tag_key_kind_counts_metadata_delete
AFTER DELETE ON media_metadata
BEGIN
    UPDATE tag_key_kind_counts
    SET files_count = files_count - (
        SELECT COUNT(*) FROM locations l
        WHERE l.content_hash = OLD.content_hash AND lower(l.extension) <> '.cbz'
    )
    WHERE key IN (
        SELECT DISTINCT t.key FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
        WHERE ct.content_hash = OLD.content_hash
    ) AND kind = OLD.media_kind;
    INSERT INTO tag_key_kind_counts (key, kind, files_count)
    SELECT tagged.key, CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END, COUNT(l.id)
    FROM (
        SELECT DISTINCT t.key FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
        WHERE ct.content_hash = OLD.content_hash
    ) tagged
    JOIN locations l ON l.content_hash = OLD.content_hash
    WHERE lower(l.extension) <> '.cbz'
    GROUP BY tagged.key, 2
    ON CONFLICT(key, kind) DO UPDATE SET files_count = files_count + excluded.files_count;
    DELETE FROM tag_key_kind_counts WHERE files_count <= 0;
END;

CREATE TRIGGER rebuild_tag_key_summaries_on_tag_rename
AFTER UPDATE OF key, value ON tags
WHEN OLD.key IS NOT NEW.key OR OLD.value IS NOT NEW.value
BEGIN
    DELETE FROM tag_key_counts
    WHERE key = OLD.key COLLATE NOCASE OR key = NEW.key COLLATE NOCASE;
    INSERT INTO tag_key_counts (key, files_count)
    SELECT t.key, COUNT(DISTINCT ct.content_hash)
    FROM tags t JOIN content_tags ct ON ct.tag_id = t.id
    WHERE t.key = OLD.key COLLATE NOCASE OR t.key = NEW.key COLLATE NOCASE
    GROUP BY t.key;
    DELETE FROM tag_namespace_counts
    WHERE key = OLD.key COLLATE NOCASE OR key = NEW.key COLLATE NOCASE;
    INSERT INTO tag_namespace_counts (key, files_count)
    SELECT t.key, COUNT(DISTINCT ct.content_hash)
    FROM tags t JOIN content_tags ct ON ct.tag_id = t.id
    WHERE t.value != '' AND (t.key = OLD.key COLLATE NOCASE OR t.key = NEW.key COLLATE NOCASE)
    GROUP BY t.key;
    DELETE FROM tag_key_kind_counts
    WHERE key = OLD.key COLLATE NOCASE OR key = NEW.key COLLATE NOCASE;
    INSERT INTO tag_key_kind_counts (key, kind, files_count)
    SELECT tagged.key, CASE
        WHEN lower(l.extension) = '.cbz' THEN 'comic'
        ELSE coalesce(
            (SELECT media_kind FROM media_metadata WHERE content_hash = l.content_hash),
            CASE
        WHEN lower(l.extension) = '.gif' THEN 'gif'
        WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
        )
    END, COUNT(*)
    FROM (
        SELECT DISTINCT ct.content_hash, t.key
        FROM content_tags ct JOIN tags t ON t.id = ct.tag_id
        WHERE t.key = OLD.key COLLATE NOCASE OR t.key = NEW.key COLLATE NOCASE
    ) tagged
    JOIN locations l ON l.content_hash = tagged.content_hash
    GROUP BY tagged.key, 2;
END;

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
                WHEN lower(NEW.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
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
                WHEN lower(NEW.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
                ELSE 'other'
            END
        )
    END)
    WHERE id = NEW.id;
END;

CREATE TRIGGER sort_kind_metadata_delete
AFTER DELETE ON media_metadata
BEGIN
    UPDATE locations
    SET sort_kind = CASE
        WHEN lower(extension) = '.gif' THEN 'gif'
        WHEN lower(extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
        WHEN lower(extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
        WHEN lower(extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
        ELSE 'other'
    END
    WHERE content_hash = OLD.content_hash AND lower(extension) <> '.cbz';
END;

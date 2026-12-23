-- Keep single edits fast in libraries with many tags. The counts these triggers
-- maintain stay the same.

-- Each trigger ends by deleting the rows that reached zero, and read the whole
-- table to find them: once for every tag of every changed file.
CREATE INDEX idx_tag_kind_counts_empty ON tag_kind_counts(files_count) WHERE files_count <= 0;
CREATE INDEX idx_tag_key_kind_counts_empty ON tag_key_kind_counts(files_count) WHERE files_count <= 0;

-- Searches by kind read sort_kind (migration 044).
CREATE INDEX idx_locations_sort_kind ON locations(sort_kind);

-- CROSS JOIN makes SQLite start from the tags of the file. It started from all
-- tags of the namespace.
DROP TRIGGER decrement_tag_counts_on_delete;
CREATE TRIGGER decrement_tag_counts_on_delete
AFTER DELETE ON content_tags
BEGIN
    UPDATE tag_namespace_counts
    SET files_count = files_count - 1
    WHERE key = (SELECT key FROM tags WHERE id = OLD.tag_id)
      AND (SELECT value FROM tags WHERE id = OLD.tag_id) != ''
      AND NOT EXISTS (
          SELECT 1
          FROM content_tags ct
          CROSS JOIN tags other ON other.id = ct.tag_id
          WHERE ct.content_hash = OLD.content_hash
            AND other.key = (SELECT key FROM tags WHERE id = OLD.tag_id)
            AND other.value != ''
      );

    UPDATE tag_key_counts
    SET files_count = files_count - 1
    WHERE key = (SELECT key FROM tags WHERE id = OLD.tag_id)
      AND NOT EXISTS (
          SELECT 1
          FROM content_tags ct
          CROSS JOIN tags other ON other.id = ct.tag_id
          WHERE ct.content_hash = OLD.content_hash
            AND other.key = (SELECT key FROM tags WHERE id = OLD.tag_id)
      );

    UPDATE tags SET files_count = files_count - 1 WHERE id = OLD.tag_id;
END;

-- SQLite runs the newest trigger first, and the one above can delete the tag that
-- this one looks up. So this one is created again, after it.
DROP TRIGGER tag_key_kind_counts_content_tag_delete;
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

-- Another value in the same namespace changes none of these counts. The former
-- condition on the key could not use an index.
DROP TRIGGER rebuild_tag_key_summaries_on_tag_rename;
CREATE TRIGGER rebuild_tag_key_summaries_on_tag_rename
AFTER UPDATE OF key, value ON tags
WHEN OLD.key IS NOT NEW.key COLLATE BINARY OR (OLD.value = '') IS NOT (NEW.value = '')
BEGIN
    DELETE FROM tag_key_counts
    WHERE key IN (OLD.key, NEW.key);
    INSERT INTO tag_key_counts (key, files_count)
    SELECT t.key, COUNT(DISTINCT ct.content_hash)
    FROM tags t JOIN content_tags ct ON ct.tag_id = t.id
    WHERE t.key IN (OLD.key, NEW.key)
    GROUP BY t.key;
    DELETE FROM tag_namespace_counts
    WHERE key IN (OLD.key, NEW.key);
    INSERT INTO tag_namespace_counts (key, files_count)
    SELECT t.key, COUNT(DISTINCT ct.content_hash)
    FROM tags t JOIN content_tags ct ON ct.tag_id = t.id
    WHERE t.value != '' AND (t.key IN (OLD.key, NEW.key))
    GROUP BY t.key;
    DELETE FROM tag_key_kind_counts
    WHERE key IN (OLD.key, NEW.key);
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
        WHERE t.key IN (OLD.key, NEW.key)
    ) tagged
    JOIN locations l ON l.content_hash = tagged.content_hash
    GROUP BY tagged.key, 2;
END;

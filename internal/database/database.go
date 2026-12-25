package database

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gooru.local/types"
	_ "gosqlite.org"
)

// splitTags is a helper to safely split the space-delimited tags_cache string.
func splitTags(cache string) []string {
	if cache == "" {
		return nil
	}
	return strings.Split(cache, " ")
}

// escapeLikeLiteral escapes SQLite LIKE metacharacters so filesystem paths are
// matched literally. The trailing wildcard is added separately by the caller.
func escapeLikeLiteral(value string) string {
	replacer := strings.NewReplacer("~", "~~", "%", "~%", "_", "~_")
	return replacer.Replace(value)
}

type Store struct {
	DB             *sql.DB
	dataSourceName string
	logger         *log.Logger
	backendClose   func() error
}

// Tx is a transaction wrapper that logs queries.
type Tx struct {
	*sql.Tx
	logger *log.Logger
}

// CreateEmptyDB ensures a database file exists at the given path.
// It creates an empty file but does not initialize any schema.
func CreateEmptyDB(dataSourceName string) error {
	// Opening and immediately closing is a standard way to create the file if it doesn't exist.
	db, err := sql.Open("sqlite3", dataSourceName)
	if err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	return SecureDBFiles(dataSourceName)
}

// NewStore opens an existing database connection. It does not perform initialization.
func NewStore(dataSourceName string, verbose bool) (*Store, error) {
	// Add `_journal=WAL` for better concurrency.
	// Add `_busy_timeout=5000` so transient writer contention waits instead of failing immediately.
	// Add `_txlock=immediate` so mutation transactions reserve SQLite's writer slot
	// before establishing a read snapshot. This prevents read-then-write callers
	// from failing with SQLITE_BUSY_SNAPSHOT after another writer commits.
	// Add `_foreign_keys=on` to enforce foreign key constraints.
	db, err := sql.Open("sqlite3", fmt.Sprintf("%s?_foreign_keys=on&_journal=WAL&_busy_timeout=5000&_txlock=immediate", dataSourceName))
	if err != nil {
		return nil, err
	}

	keepConnections(db)
	if err = db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	if err := SecureDBFiles(dataSourceName); err != nil {
		db.Close()
		return nil, err
	}

	var logOutput io.Writer
	if verbose {
		logOutput = os.Stderr
	} else {
		logOutput = io.Discard
	}
	logger := log.New(logOutput, "SQL: ", log.Ltime|log.Lmicroseconds)

	return &Store{DB: db, dataSourceName: dataSourceName, logger: logger}, nil
}

// keepConnections holds on to connections between requests. Go keeps two by
// default, and each new one reads the whole schema, so a grid that asks for many
// thumbnails at once spent most of its time there.
func keepConnections(db *sql.DB) {
	db.SetMaxIdleConns(16)
	db.SetConnMaxIdleTime(time.Minute)
}

// SecureDBFiles constrains the SQLite database and sidecar files to owner-only access.
func SecureDBFiles(dataSourceName string) error {
	for _, path := range []string{dataSourceName, dataSourceName + "-wal", dataSourceName + "-shm", dataSourceName + "-journal"} {
		if err := os.Chmod(path, 0600); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("secure database file %s: %w", path, err)
		}
	}
	return nil
}

// Close closes the database connection.
func (s *Store) Close() error {
	var err error
	if s.backendClose != nil {
		err = s.backendClose()
	} else {
		err = s.DB.Close()
	}
	if secureErr := SecureDBFiles(s.dataSourceName); err == nil {
		err = secureErr
	}
	return err
}

func logQuery(logger *log.Logger, query string, args []interface{}) {
	logger.Printf("QUERY: %s\n-- ARGS: %d bound values redacted", query, len(args))
}

// Begin starts a new transaction.
func (s *Store) Begin() (*Tx, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	return &Tx{Tx: tx, logger: s.logger}, nil
}

// Querier implementations for logging on Store
func (s *Store) Exec(query string, args ...interface{}) (sql.Result, error) {
	logQuery(s.logger, query, args)
	return s.DB.Exec(query, args...)
}
func (s *Store) Query(query string, args ...interface{}) (*sql.Rows, error) {
	logQuery(s.logger, query, args)
	return s.DB.Query(query, args...)
}
func (s *Store) QueryRow(query string, args ...interface{}) *sql.Row {
	logQuery(s.logger, query, args)
	return s.DB.QueryRow(query, args...)
}

// Querier implementations for logging on Tx
func (tx *Tx) Exec(query string, args ...interface{}) (sql.Result, error) {
	logQuery(tx.logger, query, args)
	return tx.Tx.Exec(query, args...)
}
func (tx *Tx) Query(query string, args ...interface{}) (*sql.Rows, error) {
	logQuery(tx.logger, query, args)
	return tx.Tx.Query(query, args...)
}
func (tx *Tx) QueryRow(query string, args ...interface{}) *sql.Row {
	logQuery(tx.logger, query, args)
	return tx.Tx.QueryRow(query, args...)
}

// GetHashingStrategy reads the configured hashing strategy from the meta table.
func (s *Store) GetHashingStrategy() (types.HashingStrategy, error) {
	var strategy string
	err := s.QueryRow("SELECT value FROM meta WHERE key = 'hashing_strategy'").Scan(&strategy)
	if err != nil {
		return "", err // Propagates sql.ErrNoRows if not found
	}
	return types.HashingStrategy(strategy), nil
}

// SetHashingStrategy saves the chosen hashing strategy to the meta table.
// This is typically only done once during database initialization.
func (s *Store) SetHashingStrategy(strategy types.HashingStrategy) error {
	_, err := s.Exec("INSERT INTO meta (key, value) VALUES (?, ?)", "hashing_strategy", strategy)
	return err
}

// GetDBVersion reads the application-level database version from the meta table.
func (s *Store) GetDBVersion() (int, error) {
	var version int
	err := s.QueryRow("SELECT value FROM meta WHERE key = 'db_version'").Scan(&version)
	if err != nil {
		if err == sql.ErrNoRows {
			// If the key doesn't exist, it's an un-versioned or corrupt DB.
			return 0, fmt.Errorf("db_version key not found in meta table")
		}
		return 0, err
	}
	return version, nil
}

// IsInitialized checks if the database schema appears to be initialized.
func (s *Store) IsInitialized() (bool, error) {
	var name string
	// The schema_migrations table is the source of truth for whether migrations have run.
	query := "SELECT name FROM sqlite_master WHERE type='table' AND name='schema_migrations'"
	err := s.QueryRow(query).Scan(&name)
	if err != nil {
		if err == sql.ErrNoRows {
			return false, nil // Table not found, so not initialized.
		}
		return false, err // A real database error occurred.
	}
	return true, nil
}

type Querier interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
	Query(query string, args ...interface{}) (*sql.Rows, error)
	QueryRow(query string, args ...interface{}) *sql.Row
}

// GetOrCreateContent inserts a content hash if it doesn't exist.
// It returns true if a new row was inserted, indicating brand new content.
func (s *Store) GetOrCreateContent(q Querier, hash string) (bool, error) {
	res, err := q.Exec("INSERT OR IGNORE INTO contents (hash) VALUES (?)", hash)
	if err != nil {
		return false, err
	}
	rowsAffected, err := res.RowsAffected()
	if err != nil {
		// This path is highly unlikely with go-sqlite3 but handle it for robustness.
		return false, err
	}
	return rowsAffected > 0, nil
}

// ContentExists reports whether a content hash is already tracked.
func (s *Store) ContentExists(hash string) (bool, error) {
	var exists int
	err := s.QueryRow("SELECT 1 FROM contents WHERE hash = ? LIMIT 1", hash).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) UpsertMediaMetadata(meta types.MediaMetadata) error {
	return s.BatchUpsertMediaMetadata([]types.MediaMetadata{meta})
}

// BatchUpsertMediaMetadata persists metadata in bounded multi-row statements.
// Input order remains significant when multiple locations resolve to the same
// content hash: the last metadata row wins, matching repeated single upserts.
func (s *Store) BatchUpsertMediaMetadata(metadata []types.MediaMetadata) error {
	const columns = 11 // ordinal, location_id, and nine metadata values
	const rowPlaceholders = "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"

	for placeholders, args := range bindRowBatches(metadata, rowPlaceholders, columns, func(args []any, meta types.MediaMetadata, index int) {
		args[0], args[1], args[2] = index, meta.LocationID, meta.MediaKind
		args[3], args[4], args[5] = meta.MimeType, meta.ImageWidth, meta.ImageHeight
		args[6], args[7], args[8] = meta.VideoWidth, meta.VideoHeight, meta.DurationSeconds
		args[9], args[10] = meta.FrameCount, meta.PageCount
	}) {
		query := `
			WITH input (
				ordinal, location_id, media_kind, mime_type, image_width, image_height,
				video_width, video_height, duration_seconds, frame_count, page_count
			) AS (VALUES ` + placeholders + `),
			resolved AS (
				SELECT input.ordinal, l.content_hash, input.media_kind, input.mime_type,
					input.image_width, input.image_height, input.video_width, input.video_height,
					input.duration_seconds, input.frame_count, input.page_count
				FROM input
				JOIN locations l ON l.id = input.location_id
			),
			latest AS (
				SELECT resolved.*
				FROM resolved
				WHERE NOT EXISTS (
					SELECT 1
					FROM resolved newer
					WHERE newer.content_hash = resolved.content_hash
					  AND newer.ordinal > resolved.ordinal
				)
			)
			INSERT INTO media_metadata (
				content_hash, media_kind, mime_type, image_width, image_height,
				video_width, video_height, duration_seconds, frame_count, page_count, updated_at
			)
			SELECT content_hash, media_kind, mime_type, image_width, image_height,
				video_width, video_height, duration_seconds, frame_count, page_count, CURRENT_TIMESTAMP
			FROM latest
			WHERE true
			ON CONFLICT(content_hash) DO UPDATE SET
				media_kind=excluded.media_kind,
				mime_type=excluded.mime_type,
				image_width=excluded.image_width,
				image_height=excluded.image_height,
				video_width=excluded.video_width,
				video_height=excluded.video_height,
				duration_seconds=excluded.duration_seconds,
				frame_count=excluded.frame_count,
				page_count=excluded.page_count,
				updated_at=CURRENT_TIMESTAMP
		`
		if _, err := s.Exec(query, args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetMediaMetadata(locationID int64) (types.MediaMetadata, error) {
	var meta types.MediaMetadata
	meta.LocationID = locationID
	err := s.QueryRow(`
        SELECT mm.media_kind, mm.mime_type, mm.image_width, mm.image_height, mm.video_width, mm.video_height, mm.duration_seconds, mm.frame_count, mm.page_count
        FROM locations l
        JOIN media_metadata mm ON mm.content_hash = l.content_hash
        WHERE l.id = ?
    `, locationID).Scan(&meta.MediaKind, &meta.MimeType, &meta.ImageWidth, &meta.ImageHeight, &meta.VideoWidth, &meta.VideoHeight, &meta.DurationSeconds, &meta.FrameCount, &meta.PageCount)
	return meta, err
}

// GetOrCreateLocation ensures a file path for a given content hash exists.
// The tags_cache will be populated by a database trigger.
func (s *Store) GetOrCreateLocation(q Querier, hash, path string, size int64, modTime int64, extension string) error {
	_, err := q.Exec("INSERT OR IGNORE INTO locations (public_id, content_hash, path, size_bytes, mod_time, extension) VALUES ('file_' || lower(hex(randomblob(16))), ?, ?, ?, ?, ?)", hash, path, size, modTime, extension)
	return err
}

// UpdateContentLocation atomically replaces the location for a given content hash.
// This handles file moves/renames cleanly.
func (s *Store) UpdateContentLocation(q Querier, hash, path string, size int64, modTime int64, extension string) error {
	// Remove any old locations for this content.
	if _, err := q.Exec("DELETE FROM locations WHERE content_hash = ?", hash); err != nil {
		return err
	}
	// Insert the new, current location. The new trigger will populate the tags_cache automatically.
	_, err := q.Exec("INSERT INTO locations (public_id, content_hash, path, size_bytes, mod_time, extension) VALUES ('file_' || lower(hex(randomblob(16))), ?, ?, ?, ?, ?)", hash, path, size, modTime, extension)
	return err
}

// FindContentHashByPath finds a content hash by its file path.
func (s *Store) FindContentHashByPath(path string) (string, error) {
	var hash string
	err := s.QueryRow("SELECT content_hash FROM locations WHERE path = ?", path).Scan(&hash)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil // Return empty string and no error if not found
		}
		return "", err
	}
	return hash, nil
}

// GetLocationByPath finds a location's metadata by its file path.
func (s *Store) GetLocationByPath(path string) (types.LocationInfo, error) {
	var loc types.LocationInfo
	err := s.QueryRow("SELECT content_hash, size_bytes, mod_time, tags_cache FROM locations WHERE path = ?", path).Scan(&loc.Hash, &loc.Size, &loc.ModTime, &loc.TagsCache)
	if err != nil {
		// This will correctly propagate sql.ErrNoRows
		return types.LocationInfo{}, err
	}
	loc.Path = path
	return loc, nil
}

// GetOrCreateTag finds a tag by key/value or creates it, returning its ID.
func (s *Store) GetOrCreateTag(q Querier, key, value string) (int64, error) {
	var id int64
	err := q.QueryRow("SELECT id FROM tags WHERE key = ? AND value = ?", key, value).Scan(&id)
	if err == nil {
		return id, nil // Found it
	}
	if err != sql.ErrNoRows {
		return 0, err // A real error occurred
	}

	// Not found, so create it
	res, err := q.Exec("INSERT INTO tags (key, value) VALUES (?, ?)", key, value)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetTagID retrieves a tag's ID by its key/value.
func (s *Store) GetTagID(key, value string) (int64, error) {
	var id int64
	err := s.QueryRow("SELECT id FROM tags WHERE key = ? AND value = ?", key, value).Scan(&id)
	return id, err
}

// AssociateTag links a tag with a content hash. The database trigger will handle updating the cache.
func (s *Store) AssociateTag(q Querier, hash string, tagID int64) error {
	_, err := q.Exec("INSERT OR IGNORE INTO content_tags (content_hash, tag_id) VALUES (?, ?)", hash, tagID)
	return err
}

// DisassociateTag removes a link between a tag and a content hash. The database trigger will handle updating the cache.
func (s *Store) DisassociateTag(q Querier, hash string, tagID int64) error {
	_, err := q.Exec("DELETE FROM content_tags WHERE content_hash = ? AND tag_id = ?", hash, tagID)
	return err
}

// ClearTagsForContent removes all tag associations for a given content hash. The database trigger will handle updating the cache.
func (s *Store) ClearTagsForContent(q Querier, hash string) error {
	_, err := q.Exec("DELETE FROM content_tags WHERE content_hash = ?", hash)
	return err
}

// GetTagsForContent retrieves all tags for a given content hash.
func (s *Store) GetTagsForContent(hash string) ([]string, error) {
	query := `
		SELECT t.key, t.value
		FROM tags t 
		JOIN content_tags ct ON t.id = ct.tag_id 
		WHERE ct.content_hash = ? ORDER BY t.key, t.value`
	rows, err := s.Query(query, hash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanTagStrings(rows)
}

func scanTagStrings(rows *sql.Rows) ([]string, error) {
	var tags []string
	for rows.Next() {
		var tag types.ParsedTag
		if err := rows.Scan(&tag.Key, &tag.Value); err != nil {
			return nil, err
		}
		tags = append(tags, parsedTagString(tag))
	}
	return tags, rows.Err()
}

func scanStringsInto(rows *sql.Rows, out []string) ([]string, error) {
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

func scanStrings(rows *sql.Rows) ([]string, error) {
	return scanStringsInto(rows, nil)
}

// ListAllFiles retrieves all file paths from the database.
func (s *Store) ListAllFiles() ([]string, error) {
	rows, err := s.Query("SELECT path FROM locations ORDER BY path")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanStrings(rows)
}

// CountAllFiles counts all location records in the database.
func (s *Store) CountAllFiles() (int, error) {
	var count int
	err := s.QueryRow("SELECT COALESCE(SUM(files_count), 0) FROM kind_counts").Scan(&count)
	return count, err
}

// GetHashToTagsCacheMap retrieves a map of content hashes to their cached tag strings.
func (s *Store) GetHashToTagsCacheMap() (map[string]string, error) {
	// We only need one entry per hash, so GROUP BY is appropriate.
	rows, err := s.Query("SELECT content_hash, tags_cache FROM locations GROUP BY content_hash")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cacheMap := make(map[string]string)
	for rows.Next() {
		var hash, cache string
		if err := rows.Scan(&hash, &cache); err != nil {
			return nil, err
		}
		cacheMap[hash] = cache
	}
	return cacheMap, rows.Err()
}

// ListFilesByTag retrieves all file paths for a given tag.
func (s *Store) ListFilesByTag(key, value string) ([]string, error) {
	rows, err := s.Query(`
		SELECT l.path
		FROM locations l
		JOIN content_tags ct ON l.content_hash = ct.content_hash
		JOIN tags t ON ct.tag_id = t.id
		WHERE t.key = ? AND t.value = ? ORDER BY l.path`, key, value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanStrings(rows)
}

// GetAllContentHashes retrieves a set of all known content hashes for fast lookups.
func (s *Store) GetAllContentHashes() (map[string]struct{}, error) {
	rows, err := s.Query("SELECT hash FROM contents")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hashes := make(map[string]struct{})
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, err
		}
		hashes[hash] = struct{}{}
	}
	return hashes, rows.Err()
}

type sizeToHashesRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

func sizeToHashesMapFromRows(rows sizeToHashesRows) (map[int64][]string, error) {
	// Using a map to a map to easily handle unique hashes per size
	tempMap := make(map[int64]map[string]struct{})

	for rows.Next() {
		var size int64
		var hash string
		if err := rows.Scan(&size, &hash); err != nil {
			return nil, err
		}
		if _, ok := tempMap[size]; !ok {
			tempMap[size] = make(map[string]struct{})
		}
		tempMap[size][hash] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Convert to the final structure only after the full authoritative query succeeded.
	finalMap := make(map[int64][]string)
	for size, hashes := range tempMap {
		finalMap[size] = make([]string, 0, len(hashes))
		for hash := range hashes {
			finalMap[size] = append(finalMap[size], hash)
		}
	}
	return finalMap, nil
}

// GetSizeToHashesMap retrieves a map of file sizes to a list of hashes of files with that size.
func (s *Store) GetSizeToHashesMap() (map[int64][]string, error) {
	rows, err := s.Query("SELECT size_bytes, content_hash FROM locations")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return sizeToHashesMapFromRows(rows)
}

// GetLocationsForDirs retrieves a map of all known paths to their content hashes for the given directories.
func (s *Store) GetLocationsForDirs(dirs []string) (map[string]types.LocationInfo, error) {
	locations := make(map[string]types.LocationInfo)
	patterns := make([]string, len(dirs))
	for i, dir := range dirs {
		patterns[i] = escapeLikeLiteral(dir+string(filepath.Separator)) + "%"
	}
	for placeholders, args := range bindValueBatches(patterns, "(?)") {
		rows, err := s.Query(`
			WITH requested(pattern) AS (VALUES `+placeholders+`)
			SELECT l.path, l.content_hash, l.size_bytes, l.mod_time, l.extension, l.tags_cache
			FROM locations l
			WHERE EXISTS (
				SELECT 1 FROM requested
				WHERE l.path LIKE requested.pattern ESCAPE '~'
			)
		`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var path string
			var info types.LocationInfo
			if err := rows.Scan(&path, &info.Hash, &info.Size, &info.ModTime, &info.Extension, &info.TagsCache); err != nil {
				rows.Close()
				return nil, err
			}
			locations[path] = info
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return locations, nil
}

// ApplyRelinkAdditions transactionally adds new locations.
func (s *Store) ApplyRelinkAdditions(toAdd map[string]types.LocationInfo) (int, error) {
	if len(toAdd) == 0 {
		return 0, nil
	}

	tx, err := s.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	added, err := s.ApplyRelinkAdditionsTx(tx, toAdd)
	if err != nil {
		return 0, err
	}

	return added, tx.Commit()
}

// ApplyRelinkAdditionsTx adds new locations within an existing transaction.
func (s *Store) ApplyRelinkAdditionsTx(q Querier, toAdd map[string]types.LocationInfo) (int, error) {
	if len(toAdd) == 0 {
		return 0, nil
	}

	const columns = 5 // content_hash, path, size_bytes, mod_time, extension
	const rowPlaceholders = "('file_' || lower(hex(randomblob(16))), ?, ?, ?, ?, ?)"
	var locationsAdded int
	insertBatch := func(batch []types.LocationInfo) error {
		for placeholders, args := range bindRowBatches(batch, rowPlaceholders, columns, func(args []any, info types.LocationInfo, _ int) {
			args[0], args[1], args[2] = info.Hash, info.Path, info.Size
			args[3], args[4] = info.ModTime, info.Extension
		}) {
			query := "INSERT OR IGNORE INTO locations (public_id, content_hash, path, size_bytes, mod_time, extension) VALUES " + placeholders
			res, err := q.Exec(query, args...)
			if err != nil {
				return err
			}
			added, _ := res.RowsAffected()
			locationsAdded += int(added)
		}
		return nil
	}

	// Bound the temporary row buffer even when a relink contains millions of files.
	batch := make([]types.LocationInfo, 0, min(len(toAdd), maxVars/columns))
	for path, info := range toAdd {
		info.Path = path
		batch = append(batch, info)
		if len(batch) == cap(batch) {
			if err := insertBatch(batch); err != nil {
				return 0, err
			}
			batch = batch[:0]
		}
	}
	if err := insertBatch(batch); err != nil {
		return 0, err
	}

	return locationsAdded, nil
}

// RemoveLocationsByPath transactionally removes locations by their paths.
func (s *Store) RemoveLocationsByPath(paths []string) (int, error) {
	if len(paths) == 0 {
		return 0, nil
	}

	tx, err := s.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	removed, err := s.RemoveLocationsByPathTx(tx, paths)
	if err != nil {
		return 0, err
	}

	return removed, tx.Commit()
}

// RemoveLocationsByPathTx removes locations by their paths within an existing transaction.
func (s *Store) RemoveLocationsByPathTx(q Querier, paths []string) (int, error) {
	if len(paths) == 0 {
		return 0, nil
	}

	var totalRemoved int
	for placeholders, args := range stringBindBatches(paths) {
		query := "DELETE FROM locations WHERE path IN (" + placeholders + ")"
		res, err := q.Exec(query, args...)
		if err != nil {
			return 0, err
		}
		removed, _ := res.RowsAffected()
		totalRemoved += int(removed)
	}

	return totalRemoved, nil
}

// UpdatePath updates a location's path and metadata, with checks for existence.
func (s *Store) UpdatePath(absOldPath string, newInfo types.LocationInfo, displayOldPath, displayNewPath string) error {
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 1. Check if new path already exists
	var dummy int
	err = tx.QueryRow("SELECT 1 FROM locations WHERE path = ?", newInfo.Path).Scan(&dummy)
	if err != sql.ErrNoRows {
		if err == nil { // A row was found
			return fmt.Errorf("new path already exists in database: %s", displayNewPath)
		}
		return fmt.Errorf("db check for new path failed: %w", err) // Other DB error
	}

	// 2. Perform the update
	res, err := tx.Exec(`
		UPDATE locations SET path = ?, size_bytes = ?, mod_time = ?, extension = ?
		WHERE path = ?`,
		newInfo.Path, newInfo.Size, newInfo.ModTime, newInfo.Extension, absOldPath,
	)
	if err != nil {
		return err
	}

	// 3. Check if the update was successful
	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected == 0 {
		return fmt.Errorf("old path not found in database: %s", displayOldPath)
	}

	return tx.Commit()
}

func tagMatchCondition(tags []types.ParsedTag) (string, []interface{}) {
	clauses := make([]string, len(tags))
	args := make([]interface{}, 0, len(tags)*2)
	for i, tag := range tags {
		clauses[i] = "(t.key = ? AND t.value = ?)"
		args = append(args, tag.Key, tag.Value)
	}
	return strings.Join(clauses, " OR "), args
}

func tagFilteredLocationsQuery(projection string, tags, notTags []types.ParsedTag) (string, []interface{}) {
	positiveWhere, args := tagMatchCondition(tags)
	var queryBuilder strings.Builder
	queryBuilder.WriteString(fmt.Sprintf(`
		WITH positive_hashes AS (
			SELECT ct.content_hash
			FROM content_tags ct
			JOIN tags t ON ct.tag_id = t.id
			WHERE %s
			GROUP BY ct.content_hash
			HAVING COUNT(t.id) = ?
		)`, positiveWhere))
	args = append(args, len(tags))

	if len(notTags) > 0 {
		negativeWhere, negativeArgs := tagMatchCondition(notTags)
		args = append(args, negativeArgs...)
		queryBuilder.WriteString(fmt.Sprintf(`,
		negative_hashes AS (
			SELECT DISTINCT ct.content_hash
			FROM content_tags ct
			JOIN tags t ON ct.tag_id = t.id
			WHERE %s
		)`, negativeWhere))
	}

	queryBuilder.WriteString(`
		SELECT ` + projection + `
		FROM locations l
		JOIN positive_hashes ph ON l.content_hash = ph.content_hash`)
	if len(notTags) > 0 {
		queryBuilder.WriteString(`
		LEFT JOIN negative_hashes nh ON l.content_hash = nh.content_hash
		WHERE nh.content_hash IS NULL`)
	}
	queryBuilder.WriteString(` ORDER BY l.path`)
	return queryBuilder.String(), args
}

// ListFilesByTagsAnd retrieves all file paths for files matching all `tags` but none of the `notTags`.
func (s *Store) ListFilesByTagsAnd(tags []types.ParsedTag, notTags []types.ParsedTag) ([]string, error) {
	if len(tags) == 0 {
		return []string{}, nil
	}

	query, args := tagFilteredLocationsQuery("l.path", tags, notTags)
	rows, err := s.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanStrings(rows)
}

func scanBasicFileInfos(rows *sql.Rows) ([]types.FileInfo, error) {
	var files []types.FileInfo
	for rows.Next() {
		var file types.FileInfo
		var tagsCache string
		if err := rows.Scan(&file.ID, &file.Path, &file.Hash, &file.Size, &file.ModTime, &file.AddedAt, &tagsCache); err != nil {
			return nil, err
		}
		file.Tags = splitTags(tagsCache)
		files = append(files, file)
	}
	return files, rows.Err()
}

// GetAllFilesInfo retrieves detailed info for all files from the database using the cache.
func (s *Store) GetAllFilesInfo() ([]types.FileInfo, error) {
	query := `SELECT id, path, content_hash, size_bytes, mod_time, added_at, tags_cache FROM locations ORDER BY path`

	rows, err := s.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanBasicFileInfos(rows)
}

// GetAllFilesInfoPage retrieves one bounded page of file info from the database.
func (s *Store) GetAllFilesInfoPage(limit int, offset int) ([]types.FileInfo, error) {
	query := `SELECT id, path, content_hash, size_bytes, mod_time, added_at, tags_cache FROM locations ORDER BY path LIMIT ? OFFSET ?`

	rows, err := s.Query(query, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanBasicFileInfos(rows)
}

// GetFileInfoByLocationID retrieves detailed info for one tracked file location.
func (s *Store) GetFileInfoByLocationID(id int64) (types.FileInfo, error) {
	query := `SELECT ` + fileInfoColumns() + ` FROM locations l LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash WHERE l.id = ?`
	files, err := s.scanFileInfos(query, id)
	if err != nil {
		return types.FileInfo{}, err
	}
	if len(files) == 0 {
		return types.FileInfo{}, sql.ErrNoRows
	}
	return files[0], nil
}

func (s *Store) GetLocationPublicID(id int64) (string, error) {
	var publicID string
	err := s.QueryRow(`SELECT public_id FROM locations WHERE id = ?`, id).Scan(&publicID)
	return publicID, err
}

func (s *Store) GetLocationIDByPublicID(publicID string) (int64, error) {
	var id int64
	err := s.QueryRow(`SELECT id FROM locations WHERE public_id = ?`, publicID).Scan(&id)
	return id, err
}

// GetFileInfoByPath retrieves detailed info for one tracked file path without hashing the file.
func (s *Store) GetFileInfoByPath(path string) (types.FileInfo, error) {
	query := `SELECT ` + fileInfoColumns() + ` FROM locations l LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash WHERE l.path = ?`
	files, err := s.scanFileInfos(query, path)
	if err != nil {
		return types.FileInfo{}, err
	}
	if len(files) == 0 {
		return types.FileInfo{}, sql.ErrNoRows
	}
	return files[0], nil
}

// GetFilesInfoByTag retrieves info for all files for a given tag using the cache.
func (s *Store) GetFilesInfoByTag(key, value string) ([]types.FileInfo, error) {
	query := `
		SELECT l.id, l.path, l.content_hash, l.size_bytes, l.mod_time, l.added_at, l.tags_cache
		FROM locations l
		JOIN content_tags ct ON l.content_hash = ct.content_hash
		JOIN tags t ON ct.tag_id = t.id
		WHERE t.key = ? AND t.value = ?
		ORDER BY l.path`

	rows, err := s.Query(query, key, value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanBasicFileInfos(rows)
}

// GetFilesInfoByTagsAnd retrieves info for all files matching all `tags` but none of the `notTags`.
func (s *Store) GetFilesInfoByTagsAnd(tags []types.ParsedTag, notTags []types.ParsedTag) ([]types.FileInfo, error) {
	if len(tags) == 0 {
		return []types.FileInfo{}, nil
	}

	query, args := tagFilteredLocationsQuery(
		"l.id, l.path, l.content_hash, l.size_bytes, l.mod_time, l.added_at, l.tags_cache",
		tags,
		notTags,
	)
	rows, err := s.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanBasicFileInfos(rows)
}

// GetAllTags retrieves all unique tags from the database.
// This includes synthesized simple tags for keys that only have key-value pairs.
func (s *Store) GetAllTags() ([]string, error) {
	return s.GetTags(0)
}

// GetTags retrieves unique tags from the database, optionally bounded by limit.
// This includes synthesized simple tags for keys that only have key-value pairs.
// Of the unlisted keys, only that simple tag is included.
func (s *Store) GetTags(limit int, unlisted ...string) ([]string, error) {
	limitSQL := ""
	args := []any{jsonList(unlisted)}
	if limit > 0 {
		limitSQL = " LIMIT ?"
		args = append(args, limit)
	}
	query := `
		SELECT key, value FROM tags WHERE key NOT IN (SELECT value FROM json_each(?))
		UNION
		SELECT DISTINCT key, '' AS value FROM tags
		ORDER BY key, value` + limitSQL
	rows, err := s.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanTagStrings(rows)
}

// GetAllTagsWithCounts retrieves all tags and their usage counts, sorted by count descending.
// It always includes a row for each unique tag key (e.g. 'photo') with its aggregate count,
// as well as rows for specific key-value tags (e.g. 'photo:album1').
func (s *Store) GetAllTagsWithCounts() ([]types.TagWithCount, error) {
	return s.GetTagsWithCounts(0)
}

func scanTagWithCounts(rows *sql.Rows) ([]types.TagWithCount, error) {
	var out []types.TagWithCount
	for rows.Next() {
		var item types.TagWithCount
		if err := rows.Scan(&item.Tag, &item.Count); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetTagsWithCounts retrieves tags and their usage counts, sorted by count descending.
// A positive limit constrains the number of returned rows for bounded tag-index UIs.
// Of the unlisted keys, only the row of the key is included.
func (s *Store) GetTagsWithCounts(limit int, unlisted ...string) ([]types.TagWithCount, error) {
	limitSQL := ""
	args := []any{jsonList(unlisted)}
	if limit > 0 {
		limitSQL = " LIMIT ?"
		args = append(args, limit)
	}
	query := `
		SELECT key AS tag_str, files_count AS final_count
		FROM tag_key_counts
		WHERE files_count > 0
		UNION ALL
		SELECT key || ':' || value AS tag_str, files_count AS final_count
		FROM tags
		WHERE value != '' AND files_count > 0 AND key NOT IN (SELECT value FROM json_each(?))
		ORDER BY final_count DESC, tag_str ASC
	` + limitSQL
	rows, err := s.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanTagWithCounts(rows)
}

// CountTagsWithCounts returns the number of rows GetTagsWithCounts would
// return without a limit, so bounded tag lists can still report the total.
func (s *Store) CountTagsWithCounts(unlisted ...string) (int, error) {
	var total int
	err := s.QueryRow(`
		SELECT
			(SELECT COUNT(*) FROM tag_key_counts WHERE files_count > 0) +
			(SELECT COUNT(*) FROM tags WHERE value != '' AND files_count > 0 AND key NOT IN (SELECT value FROM json_each(?)))
	`, jsonList(unlisted)).Scan(&total)
	return total, err
}

// CountTags returns the number of rows GetTags would return without a limit.
func (s *Store) CountTags(unlisted ...string) (int, error) {
	var total int
	err := s.QueryRow(`
		SELECT COUNT(*) FROM (
			SELECT key, value FROM tags WHERE key NOT IN (SELECT value FROM json_each(?))
			UNION
			SELECT DISTINCT key, '' AS value FROM tags
		)
	`, jsonList(unlisted)).Scan(&total)
	return total, err
}

// CountTagsOfKeys returns how many tags with a value are in use for each key.
func (s *Store) CountTagsOfKeys(keys []string) ([]types.TagWithCount, error) {
	rows, err := s.Query(`
		SELECT key, COUNT(*) FROM tags
		WHERE value != '' AND files_count > 0 AND key IN (SELECT value FROM json_each(?))
		GROUP BY key ORDER BY key
	`, jsonList(keys))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTagWithCounts(rows)
}

// jsonList passes strings to SQLite's json_each.
func jsonList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	data, _ := json.Marshal(items)
	return string(data)
}

// ListTagSuggestions finds tags that start with the prefix, or without a colon in
// it, of which any part does. Tags of the unlisted keys are only found by a
// prefix that names their key and a colon.
func (s *Store) ListTagSuggestions(prefix string, limit int, unlisted ...string) ([]types.TagWithCount, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	prefix = strings.TrimSpace(prefix)
	like := prefix + "%"
	if strings.Contains(prefix, ":") {
		unlisted = nil
	}

	var rows *sql.Rows
	var err error
	switch {
	case strings.ContainsAny(prefix, "%_"):
		// Preserve historical raw-LIKE wildcard behavior. Key aggregates use
		// the maintained distinct-per-content summary, while direct plain-tag
		// rows remain a compatibility fallback for callers with synthetic data.
		rows, err = s.Query(`
			SELECT tag_str, files_count FROM (
				SELECT key AS tag_str, files_count FROM tag_key_counts
				WHERE files_count > 0 AND key LIKE ?
				UNION ALL
				SELECT t.key AS tag_str, t.files_count FROM tags t
				WHERE t.value = '' AND t.files_count > 0 AND t.key LIKE ?
				  AND NOT EXISTS (SELECT 1 FROM tag_key_counts k WHERE k.key = t.key AND k.files_count > 0)
				UNION ALL
				SELECT key || ':' || value AS tag_str, files_count FROM tags
				WHERE value != '' AND key LIKE ? AND key || ':' || value LIKE ?
				  AND key NOT IN (SELECT value FROM json_each(?))
			)
			ORDER BY files_count DESC, tag_str ASC
			LIMIT ?
		`, like, like, wildcardKeyPrefix(prefix)+"%", like, jsonList(unlisted), limit)
	case strings.Contains(prefix, ":"):
		namespace, valuePrefix, _ := strings.Cut(prefix, ":")
		namespace, valuePrefix = strings.TrimSpace(namespace), strings.TrimSpace(valuePrefix)
		if tags, ok, err := s.popularTagValueSuggestions(namespace, valuePrefix, false, limit); err != nil || ok {
			return tags, err
		}
		rows, err = s.Query(`
			SELECT key || ':' || value AS tag_str, files_count
			FROM tags
			WHERE value != '' AND key = ? AND value LIKE ?
			ORDER BY files_count DESC, tag_str ASC
			LIMIT ?
		`, namespace, valuePrefix+"%", limit)
	default:
		if tags, ok, err := s.popularTagSuggestions(prefix, limit, unlisted); err != nil || ok {
			return tags, err
		}
		rows, err = s.Query(`
			SELECT tag_str, files_count FROM (
				SELECT key AS tag_str, files_count FROM tag_key_counts
				WHERE files_count > 0 AND key LIKE ?
				UNION ALL
				SELECT t.key AS tag_str, t.files_count FROM tags t
				WHERE t.value = '' AND t.files_count > 0 AND t.key LIKE ?
				  AND NOT EXISTS (SELECT 1 FROM tag_key_counts k WHERE k.key = t.key AND k.files_count > 0)
				UNION ALL
				SELECT key || ':' || value AS tag_str, files_count FROM tags
				WHERE value != '' AND key LIKE ? AND key NOT IN (SELECT value FROM json_each(?))
				UNION ALL
				-- Use the maintained component index for names separated by ':' or '_'.
				-- An IN subquery yields each tag once even when multiple components match.
				SELECT CASE WHEN t.value = '' THEN t.key ELSE t.key || ':' || t.value END AS tag_str,
				       CASE WHEN t.value = '' THEN COALESCE(k.files_count, t.files_count) ELSE t.files_count END AS files_count
				FROM tags t
				LEFT JOIN tag_key_counts k ON t.value = '' AND k.key = t.key
				WHERE t.files_count > 0 AND NOT (t.key LIKE ?)
				  AND (t.value = '' OR t.key NOT IN (SELECT value FROM json_each(?)))
				  AND t.id IN (
				      SELECT tag_id FROM tag_completion_components WHERE component LIKE ?
				  )
			)
			ORDER BY files_count DESC, tag_str ASC
			LIMIT ?
		`, like, like, like, jsonList(unlisted), like, jsonList(unlisted), like, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTagWithCounts(rows)
}

func (s *Store) ListNamespaceSuggestions(prefix string, limit int) ([]types.TagWithCount, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	like := strings.TrimSpace(prefix) + "%"
	rows, err := s.Query(`
		SELECT key || ':' AS tag_str, files_count
		FROM tag_namespace_counts
		WHERE files_count > 0 AND key LIKE ?
		ORDER BY files_count DESC, tag_str ASC
		LIMIT ?
	`, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTagWithCounts(rows)
}

func (s *Store) ListTagValueSuggestions(namespace string, valuePrefix string, limit int) ([]types.TagWithCount, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	namespace = strings.TrimSpace(namespace)
	valuePrefix = strings.TrimSpace(valuePrefix)
	like := valuePrefix + "%"
	wildcard := strings.ContainsAny(valuePrefix, "%_")
	if tags, ok, err := s.popularTagValueSuggestions(namespace, valuePrefix, !wildcard, limit); err != nil || ok {
		return tags, err
	}
	var rows *sql.Rows
	var err error
	if wildcard {
		// Preserve the established raw-LIKE wildcard behavior.
		rows, err = s.Query(`
			SELECT key || ':' || value AS tag_str, files_count FROM tags
			WHERE value != '' AND key = ? AND value LIKE ?
			ORDER BY files_count DESC, tag_str ASC LIMIT ?
		`, namespace, like, limit)
	} else {
		rows, err = s.Query(`
			SELECT tag_str, files_count FROM (
				SELECT key || ':' || value AS tag_str, files_count FROM tags
				WHERE value != '' AND key = ? AND value LIKE ?
				UNION ALL
				SELECT t.key || ':' || t.value AS tag_str, t.files_count FROM tags t
				WHERE t.value != '' AND t.key = ? AND NOT (t.value LIKE ?)
				  AND t.id IN (SELECT tag_id FROM tag_completion_components WHERE component LIKE ?)
				  AND instr(lower('_' || replace(t.value, ':', '_')), '_' || lower(?)) > 0
			)
			ORDER BY files_count DESC, tag_str ASC LIMIT ?
		`, namespace, like, namespace, like, like, valuePrefix, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTagWithCounts(rows)
}

func (s *Store) ListTagNamespaces() ([]string, error) {
	rows, err := s.Query(`
		SELECT key
		FROM tag_namespace_counts
		ORDER BY key
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanStrings(rows)
}

func (s *Store) KindFacets() ([]types.TagWithCount, error) {
	rows, err := s.Query(`
		SELECT kind, files_count
		FROM kind_counts
		WHERE files_count > 0
		ORDER BY files_count DESC, kind ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTagWithCounts(rows)
}

func (s *Store) KindFacetsByLocationQuery(query string, args []interface{}) ([]types.TagWithCount, error) {
	finalQuery := fmt.Sprintf(`
		WITH result_locations(id) AS (%s)
		SELECT l.sort_kind AS kind, COUNT(*)
		FROM locations l
		JOIN result_locations rl ON l.id = rl.id
		GROUP BY kind
		ORDER BY COUNT(*) DESC, kind ASC
	`, query)
	rows, err := s.Query(finalQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTagWithCounts(rows)
}

func (s *Store) DeleteLocationByID(id int64) (bool, error) {
	res, err := s.Exec("DELETE FROM locations WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return affected > 0, err
}

// GetCountForTag gets the pre-calculated usage count for a specific tag.
func (s *Store) GetCountForTag(key, value string) (int, error) {
	var count int
	err := s.QueryRow("SELECT files_count FROM tags WHERE key = ? AND value = ?", key, value).Scan(&count)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return count, err
}

// GetCountForKey gets the maintained distinct-file count for a tag key.
func (s *Store) GetCountForKey(key string) (int, error) {
	var count int
	err := s.QueryRow("SELECT files_count FROM tag_key_counts WHERE key = ?", key).Scan(&count)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return count, err
}

// ExistsForKey checks if any file exists for a given tag key.
func (s *Store) ExistsForKey(key string) (bool, error) {
	var dummy int
	query := `
		SELECT 1
		FROM content_tags ct
		JOIN tags t ON ct.tag_id = t.id
		WHERE t.key = ? LIMIT 1
	`
	err := s.QueryRow(query, key).Scan(&dummy)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// Batch Helpers

const (
	// maxVars is a safe limit for SQLite's SQLITE_MAX_VARIABLE_NUMBER, which defaults to 999
	maxVars = 900
)

func parsedTagString(tag types.ParsedTag) string {
	if tag.Value == "" {
		return tag.Key
	}
	return tag.Key + ":" + tag.Value
}

func (s *Store) BatchGetTags(q Querier, parsedTags []types.ParsedTag) (map[string]int64, error) {
	tagIDMap := make(map[string]int64)
	if len(parsedTags) == 0 {
		return tagIDMap, nil
	}

	for placeholders, args := range parsedTagBindBatches(parsedTags) {
		query := `WITH requested(key, value) AS (VALUES ` + placeholders + `)
			SELECT t.id, requested.key, requested.value
			FROM requested
			JOIN tags t ON t.key = requested.key AND t.value = requested.value`

		rows, err := q.Query(query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var key, value string
			if err := rows.Scan(&id, &key, &value); err != nil {
				rows.Close()
				return nil, err
			}
			tagIDMap[parsedTagString(types.ParsedTag{Key: key, Value: value})] = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return tagIDMap, nil
}

func (s *Store) BatchGetOrCreateTags(q Querier, parsedTags []types.ParsedTag) (map[string]int64, error) {
	tagIDMap, err := s.BatchGetTags(q, parsedTags)
	if err != nil {
		return nil, err
	}

	missing := make([]types.ParsedTag, 0, len(parsedTags)-len(tagIDMap))
	seenMissing := make(map[string]struct{})
	for _, tag := range parsedTags {
		tagStr := parsedTagString(tag)
		if _, exists := tagIDMap[tagStr]; exists {
			continue
		}
		if _, exists := seenMissing[tagStr]; exists {
			continue
		}
		seenMissing[tagStr] = struct{}{}
		missing = append(missing, tag)
	}
	if len(missing) == 0 {
		return tagIDMap, nil
	}

	for placeholders, args := range parsedTagBindBatches(missing) {
		query := "INSERT OR IGNORE INTO tags (key, value) VALUES " + placeholders
		if _, err := q.Exec(query, args...); err != nil {
			return nil, err
		}
	}

	created, err := s.BatchGetTags(q, missing)
	if err != nil {
		return nil, err
	}
	for tagStr, id := range created {
		tagIDMap[tagStr] = id
	}
	return tagIDMap, nil
}

func (s *Store) BatchInsertContents(q Querier, hashes []string) error {
	for placeholders, args := range bindValueBatches(hashes, "(?)") {
		query := "INSERT OR IGNORE INTO contents (hash) VALUES " + placeholders
		if _, err := q.Exec(query, args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) BatchUpsertLocations(q Querier, locations map[string]types.LocationInfo) error {
	const columns = 6 // content_hash, path, size_bytes, mod_time, added_at, extension
	const rowPlaceholders = "('file_' || lower(hex(randomblob(16))), ?, ?, ?, ?, COALESCE(NULLIF(?, 0), CAST(strftime('%s','now') AS INTEGER)), ?)"
	return s.batchUpsertLocations(
		q,
		locations,
		"public_id, content_hash, path, size_bytes, mod_time, added_at, extension",
		rowPlaceholders,
		columns,
		func(args []any, loc types.LocationInfo) {
			args[0], args[1], args[2] = loc.Hash, loc.Path, loc.Size
			args[3], args[4], args[5] = loc.ModTime, loc.AddedAt, loc.Extension
		},
	)
}

func (s *Store) batchUpsertLocations(
	q Querier,
	locations map[string]types.LocationInfo,
	insertColumns string,
	rowPlaceholders string,
	columns int,
	fill func([]any, types.LocationInfo),
) error {
	if len(locations) == 0 {
		return nil
	}

	// Avoid copying the entire location map when a batch can contain only
	// maxVars/columns rows. Managed mappings use the same bounded row group.
	batch := make([]types.LocationInfo, 0, min(len(locations), maxVars/columns))
	insertBatch := func(locs []types.LocationInfo) error {
		for placeholders, args := range bindRowBatches(locs, rowPlaceholders, columns, func(args []any, loc types.LocationInfo, _ int) {
			fill(args, loc)
		}) {
			query := `INSERT INTO locations (` + insertColumns + `) VALUES ` +
				placeholders +
				` ON CONFLICT(path) DO UPDATE SET
					content_hash=excluded.content_hash,
					size_bytes=excluded.size_bytes,
					mod_time=excluded.mod_time,
					extension=excluded.extension`

			if _, err := q.Exec(query, args...); err != nil {
				return err
			}
			if err := s.upsertManagedStorageLocations(q, locs); err != nil {
				return err
			}
		}
		return nil
	}

	for _, loc := range locations {
		batch = append(batch, loc)
		if len(batch) == cap(batch) {
			if err := insertBatch(batch); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	return insertBatch(batch)
}

func (s *Store) upsertManagedStorageLocations(q Querier, locations []types.LocationInfo) error {
	managed := make([]types.LocationInfo, 0, len(locations))
	for _, loc := range locations {
		if strings.TrimSpace(loc.StoragePath) == "" {
			continue
		}
		managed = append(managed, loc)
	}

	for placeholders, args := range bindPairBatches(managed, "(?, ?)", func(loc types.LocationInfo) (any, any) {
		return loc.StoragePath, loc.Path
	}) {
		query := `WITH managed(physical_path, path) AS (VALUES ` + placeholders + `)
			INSERT INTO managed_storage_locations (location_id, physical_path)
			SELECT l.id, managed.physical_path
			FROM managed
			JOIN locations l ON l.path = managed.path
			WHERE true
			ON CONFLICT(location_id) DO UPDATE SET physical_path = excluded.physical_path`
		if _, err := q.Exec(query, args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) BatchClearTagsForContent(q Querier, hashes []string) (int64, error) {
	if len(hashes) == 0 {
		return 0, nil
	}

	var totalAffected int64
	for placeholders, args := range stringBindBatches(hashes) {
		query := "DELETE FROM content_tags WHERE content_hash IN (" + placeholders + ")"

		res, err := q.Exec(query, args...)
		if err != nil {
			return 0, err
		}
		affected, _ := res.RowsAffected()
		totalAffected += affected
	}
	return totalAffected, nil
}

type ContentTagPair struct {
	ContentHash string
	TagID       int64
}

func (s *Store) BatchAssociateTags(q Querier, pairs []ContentTagPair) (int64, error) {
	if len(pairs) == 0 {
		return 0, nil
	}
	var totalAffected int64
	for placeholders, args := range contentTagPairBindBatches(pairs) {
		query := "INSERT OR IGNORE INTO content_tags (content_hash, tag_id) VALUES " + placeholders

		res, err := q.Exec(query, args...)
		if err != nil {
			return 0, err
		}
		affected, _ := res.RowsAffected()
		totalAffected += affected
	}
	return totalAffected, nil
}

func (s *Store) BatchFindContentHashesByPaths(paths []string) (map[string]string, error) {
	if len(paths) == 0 {
		return make(map[string]string), nil
	}
	pathMap := make(map[string]string)

	for placeholders, args := range stringBindBatches(paths) {
		query := "SELECT path, content_hash FROM locations WHERE path IN (" + placeholders + ")"

		rows, err := s.Query(query, args...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var path, hash string
			if err := rows.Scan(&path, &hash); err != nil {
				rows.Close()
				return nil, err
			}
			pathMap[path] = hash
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return pathMap, nil
}

func (s *Store) BatchGetLocationsByPaths(paths []string) (map[string]types.LocationInfo, error) {
	if len(paths) == 0 {
		return make(map[string]types.LocationInfo), nil
	}
	locationMap := make(map[string]types.LocationInfo)

	for placeholders, args := range stringBindBatches(paths) {
		query := "SELECT path, content_hash, size_bytes, mod_time FROM locations WHERE path IN (" + placeholders + ")"

		rows, err := s.Query(query, args...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var path string
			var loc types.LocationInfo
			if err := rows.Scan(&path, &loc.Hash, &loc.Size, &loc.ModTime); err != nil {
				rows.Close()
				return nil, err
			}
			loc.Path = path
			locationMap[path] = loc
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return locationMap, nil
}

func (s *Store) ListSavedSearches(userID string) ([]types.SavedSearch, error) {
	rows, err := s.Query(`SELECT id, user_id, name, query, sort, "order", strftime('%s', created_at), strftime('%s', updated_at) FROM saved_searches WHERE user_id = ? ORDER BY updated_at DESC, name ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSavedSearches(rows)
}

func (s *Store) GetSavedSearch(userID string, id string) (types.SavedSearch, error) {
	rows, err := s.Query(`SELECT id, user_id, name, query, sort, "order", strftime('%s', created_at), strftime('%s', updated_at) FROM saved_searches WHERE user_id = ? AND id = ?`, userID, id)
	if err != nil {
		return types.SavedSearch{}, err
	}
	defer rows.Close()
	items, err := scanSavedSearches(rows)
	if err != nil {
		return types.SavedSearch{}, err
	}
	if len(items) == 0 {
		return types.SavedSearch{}, sql.ErrNoRows
	}
	return items[0], nil
}

func (s *Store) CreateSavedSearch(item types.SavedSearch) (types.SavedSearch, error) {
	_, err := s.Exec(`
		INSERT INTO saved_searches (id, user_id, name, query, sort, "order")
		VALUES (?, ?, ?, ?, ?, ?)
	`, item.ID, item.UserID, item.Name, item.Query, item.Sort, item.Order)
	if err != nil {
		return types.SavedSearch{}, err
	}
	return s.GetSavedSearch(item.UserID, item.ID)
}

// UpdateSavedSearch saves the item. When its name changes, renameIn rewrites the
// queries of the user's other searches, which may refer to it by name.
func (s *Store) UpdateSavedSearch(item types.SavedSearch, renameIn func(query, oldName, newName string) string) (types.SavedSearch, error) {
	tx, err := s.Begin()
	if err != nil {
		return types.SavedSearch{}, err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT id, name, query FROM saved_searches WHERE user_id = ?`, item.UserID)
	if err != nil {
		return types.SavedSearch{}, err
	}
	oldName := item.Name
	others := make(map[string]string)
	for rows.Next() {
		var id, name, query string
		if err := rows.Scan(&id, &name, &query); err != nil {
			rows.Close()
			return types.SavedSearch{}, err
		}
		if id == item.ID {
			oldName = name
		} else {
			others[id] = query
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return types.SavedSearch{}, err
	}

	res, err := tx.Exec(`
		UPDATE saved_searches
		SET name = ?, query = ?, sort = ?, "order" = ?, updated_at = CURRENT_TIMESTAMP
		WHERE user_id = ? AND id = ?
	`, item.Name, item.Query, item.Sort, item.Order, item.UserID, item.ID)
	if err != nil {
		return types.SavedSearch{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return types.SavedSearch{}, err
	}
	if affected == 0 {
		return types.SavedSearch{}, sql.ErrNoRows
	}
	if oldName != item.Name {
		for id, query := range others {
			renamed := renameIn(query, oldName, item.Name)
			if renamed == query {
				continue
			}
			if _, err := tx.Exec(`UPDATE saved_searches SET query = ? WHERE user_id = ? AND id = ?`, renamed, item.UserID, id); err != nil {
				return types.SavedSearch{}, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return types.SavedSearch{}, err
	}
	return s.GetSavedSearch(item.UserID, item.ID)
}

func (s *Store) DeleteSavedSearch(userID string, id string) (bool, error) {
	res, err := s.Exec("DELETE FROM saved_searches WHERE user_id = ? AND id = ?", userID, id)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return affected > 0, err
}

func scanSavedSearches(rows *sql.Rows) ([]types.SavedSearch, error) {
	var out []types.SavedSearch
	for rows.Next() {
		var item types.SavedSearch
		if err := rows.Scan(&item.ID, &item.UserID, &item.Name, &item.Query, &item.Sort, &item.Order, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) BatchDisassociateTags(q Querier, pairs []ContentTagPair) (int64, error) {
	if len(pairs) == 0 {
		return 0, nil
	}
	var totalAffected int64
	for placeholders, args := range contentTagPairBindBatches(pairs) {
		// Using row values `(content_hash, tag_id) IN (...)` is highly efficient.
		query := "DELETE FROM content_tags WHERE (content_hash, tag_id) IN (VALUES " + placeholders + ")"

		res, err := q.Exec(query, args...)
		if err != nil {
			return 0, err
		}
		affected, _ := res.RowsAffected()
		totalAffected += affected
	}
	return totalAffected, nil
}

// UpdateLocationPath updates a location's path using the provided querier (e.g., a transaction).
// It performs a simple update without any pre-checks.
func (s *Store) UpdateLocationPath(q Querier, oldPath, newPath string) error {
	_, err := q.Exec("UPDATE locations SET path = ? WHERE path = ?", newPath, oldPath)
	return err
}

// UpdateMovedLocation updates a location's path and metadata. Used for applying relink changes for moved files.
func (s *Store) UpdateMovedLocation(q Querier, oldPath string, newInfo types.LocationInfo) error {
	_, err := q.Exec(`
		UPDATE locations
		SET path = ?, size_bytes = ?, mod_time = ?, extension = ?
		WHERE path = ?`,
		newInfo.Path, newInfo.Size, newInfo.ModTime, newInfo.Extension, oldPath)
	return err
}

// BatchGetPathsForHashes finds all known paths for a given batch of content hashes.
func (s *Store) BatchGetPathsForHashes(q Querier, hashes []string) (map[string][]string, error) {
	if len(hashes) == 0 {
		return make(map[string][]string), nil
	}
	pathMap := make(map[string][]string)

	for placeholders, args := range stringBindBatches(hashes) {
		query := "SELECT content_hash, path FROM locations WHERE content_hash IN (" + placeholders + ")"

		rows, err := q.Query(query, args...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var hash, path string
			if err := rows.Scan(&hash, &path); err != nil {
				rows.Close()
				return nil, err
			}
			pathMap[hash] = append(pathMap[hash], path)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return pathMap, nil
}

// GetPathsByContentQuery executes a complex query for content hashes and returns their paths.
func (s *Store) GetPathsByContentQuery(query string, args []interface{}) ([]string, error) {
	finalQuery := fmt.Sprintf(`
		WITH result_hashes(hash) AS (%s)
		SELECT l.path
		FROM locations l JOIN result_hashes rh ON l.content_hash = rh.hash
		ORDER BY l.path
	`, query)

	rows, err := s.Query(finalQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanStrings(rows)
}

// GetFilesInfoByContentQuery executes a complex query for content hashes and returns their full info.
func (s *Store) GetFilesInfoByContentQuery(query string, args []interface{}) ([]types.FileInfo, error) {
	finalQuery := fmt.Sprintf(`
		WITH result_hashes(hash) AS (%s)
		SELECT l.id, l.path, l.content_hash, l.size_bytes, l.mod_time, l.added_at, l.tags_cache
		FROM locations l JOIN result_hashes rh ON l.content_hash = rh.hash
		ORDER BY l.path
	`, query)

	rows, err := s.Query(finalQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanBasicFileInfos(rows)
}

// GetFilesInfoByContentQueryPage executes a complex query and returns one bounded page.
func (s *Store) GetFilesInfoByContentQueryPage(query string, args []interface{}, limit int, offset int) ([]types.FileInfo, error) {
	finalQuery := fmt.Sprintf(`
		WITH result_hashes(hash) AS (%s)
		SELECT l.id, l.path, l.content_hash, l.size_bytes, l.mod_time, l.added_at, l.tags_cache
		FROM locations l JOIN result_hashes rh ON l.content_hash = rh.hash
		ORDER BY l.path
		LIMIT ? OFFSET ?
	`, query)
	pagedArgs := append(append([]interface{}{}, args...), limit, offset)

	rows, err := s.Query(finalQuery, pagedArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanBasicFileInfos(rows)
}

// GetFilesInfoByLocationQuerySorted executes a location-ID query and returns all matching rows in a validated order.
func (s *Store) GetFilesInfoByLocationQuerySorted(query string, args []interface{}, sort string, order string) ([]types.FileInfo, error) {
	finalQuery := fmt.Sprintf(`
		WITH result_locations(id) AS (%s)
		SELECT %s
		FROM locations l
		JOIN result_locations rl ON l.id = rl.id
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		ORDER BY %s
	`, query, fileInfoColumns(), fileSortClause(sort, order))
	return s.scanFileInfos(finalQuery, args...)
}

// GetFilesInfoByLocationQueryPageSorted executes a location-ID query and returns one bounded keyset page.
func (s *Store) GetFilesInfoByLocationQueryPageSorted(query string, args []interface{}, limit int, cursor *types.PageCursor, sort string, order string) ([]types.FileInfo, error) {
	cursorClause, cursorArgs, err := s.fileCursorClause(cursor, sort, order)
	if err != nil {
		return nil, err
	}
	finalQuery := fmt.Sprintf(`
		WITH result_locations(id) AS (%s)
		SELECT %s
		FROM locations l
		JOIN result_locations rl ON l.id = rl.id
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		WHERE 1=1 %s
		ORDER BY %s
		LIMIT ?
	`, query, fileInfoColumns(), cursorClause, fileSortClause(sort, order))
	pagedArgs := append(append([]interface{}{}, args...), cursorArgs...)
	pagedArgs = append(pagedArgs, limit)
	return s.scanFileInfos(finalQuery, pagedArgs...)
}

// GetFilesInfoByLocationQueryPageSortedOffset executes a location-ID query and returns one bounded offset page.
func (s *Store) GetFilesInfoByLocationQueryPageSortedOffset(query string, args []interface{}, limit int, offset int, sort string, order string) ([]types.FileInfo, error) {
	finalQuery := fmt.Sprintf(`
		WITH result_locations(id) AS (%s)
		SELECT %s
		FROM locations l
		JOIN result_locations rl ON l.id = rl.id
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		ORDER BY %s
		LIMIT ? OFFSET ?
	`, query, fileInfoColumns(), fileSortClause(sort, order))
	pagedArgs := append(append([]interface{}{}, args...), limit, offset)
	return s.scanFileInfos(finalQuery, pagedArgs...)
}

// GetAllFilesInfoSorted retrieves all tracked files in a validated order.
func (s *Store) GetAllFilesInfoSorted(sort string, order string) ([]types.FileInfo, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM locations l
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		ORDER BY %s
	`, fileInfoColumns(), fileSortClause(sort, order))
	return s.scanFileInfos(query)
}

// GetAllFilesInfoPageSorted retrieves one bounded keyset page with a validated sort.
func (s *Store) GetAllFilesInfoPageSorted(limit int, cursor *types.PageCursor, sort string, order string) ([]types.FileInfo, error) {
	cursorClause, cursorArgs, err := s.fileCursorClause(cursor, sort, order)
	if err != nil {
		return nil, err
	}
	query := fmt.Sprintf(`
		SELECT %s
		FROM locations l
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		WHERE 1=1 %s
		ORDER BY %s
		LIMIT ?
	`, fileInfoColumns(), cursorClause, fileSortClause(sort, order))
	args := append(cursorArgs, limit)
	return s.scanFileInfos(query, args...)
}

// GetAllFilesInfoPageSortedOffset retrieves one bounded offset page with a validated sort.
func (s *Store) GetAllFilesInfoPageSortedOffset(limit int, offset int, sort string, order string) ([]types.FileInfo, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM locations l
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		ORDER BY %s
		LIMIT ? OFFSET ?
	`, fileInfoColumns(), fileSortClause(sort, order))
	return s.scanFileInfos(query, limit, offset)
}

type fileInfoRow struct {
	file                                                    types.FileInfo
	tagsCache                                               string
	mediaKind, mimeType                                     sql.NullString
	imageWidth, imageHeight, videoWidth, videoHeight         sql.NullInt64
	frameCount, pageCount                                   sql.NullInt64
	duration                                                sql.NullFloat64
}

func (row *fileInfoRow) scanTargets(extra ...interface{}) []interface{} {
	targets := []interface{}{
		&row.file.ID, &row.file.PublicID, &row.file.Path, &row.file.Hash,
		&row.file.Size, &row.file.ModTime, &row.file.AddedAt, &row.tagsCache,
		&row.mediaKind, &row.mimeType, &row.imageWidth, &row.imageHeight,
		&row.videoWidth, &row.videoHeight, &row.duration, &row.frameCount, &row.pageCount,
	}
	return append(targets, extra...)
}

func (row *fileInfoRow) value() types.FileInfo {
	file := row.file
	file.Tags = splitTags(row.tagsCache)
	if row.mediaKind.Valid || row.mimeType.Valid {
		file.Metadata = &types.MediaMetadata{
			LocationID:      file.ID,
			MediaKind:       row.mediaKind.String,
			MimeType:        row.mimeType.String,
			ImageWidth:      nullIntPtr(row.imageWidth),
			ImageHeight:     nullIntPtr(row.imageHeight),
			VideoWidth:      nullIntPtr(row.videoWidth),
			VideoHeight:     nullIntPtr(row.videoHeight),
			DurationSeconds: nullFloatPtr(row.duration),
			FrameCount:      nullIntPtr(row.frameCount),
			PageCount:       nullIntPtr(row.pageCount),
		}
	}
	return file
}

func (s *Store) scanFileInfos(query string, args ...interface{}) ([]types.FileInfo, error) {
	rows, err := s.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []types.FileInfo
	for rows.Next() {
		var row fileInfoRow
		if err := rows.Scan(row.scanTargets()...); err != nil {
			return nil, err
		}
		files = append(files, row.value())
	}
	return files, rows.Err()
}

func fileInfoColumns() string {
	return `l.id, l.public_id, l.path, l.content_hash, l.size_bytes, l.mod_time, l.added_at, l.tags_cache,
		mm.media_kind, mm.mime_type, mm.image_width, mm.image_height,
		mm.video_width, mm.video_height, mm.duration_seconds, mm.frame_count, mm.page_count`
}

func fileSortExpression(sort string) string {
	switch sort {
	case "added":
		return "l.added_at"
	case "modified":
		return "l.mod_time"
	case "name":
		return "lower(l.path)"
	case "size":
		return "l.size_bytes"
	case "kind":
		// Materialized by migration 044 (same derivation as fileKindExpression,
		// lowercased) so kind-sorted listings and cursors can use an index.
		return "l.sort_kind"
	default:
		return "lower(l.path)"
	}
}

func fileSortClause(sort string, order string) string {
	if sort == "added" {
		return addedOrderSortClause(order)
	}
	if sort == "kind" {
		return kindSortClause(order)
	}
	return fmt.Sprintf("%s %s, l.id ASC", fileSortExpression(sort), sortOrder(order))
}

func fileKindExpression() string {
	return `CASE
		WHEN lower(l.extension) = '.cbz' THEN 'comic'
		ELSE coalesce(mm.media_kind, CASE
			WHEN lower(l.extension) = '.gif' THEN 'gif'
			WHEN lower(l.extension) IN ('.jpg', '.jpeg', '.png', '.webp', '.bmp', '.tif', '.tiff', '.heic', '.heif') THEN 'photo'
			WHEN lower(l.extension) IN ('.mp4', '.mov', '.avi', '.mkv', '.webm', '.flv', '.wmv', '.mpeg', '.mpg') THEN 'video'
			WHEN lower(l.extension) IN ('.txt', '.text', '.log', '.nfo', '.md', '.markdown', '.csv', '.tsv', '.json', '.xml', '.yaml', '.yml', '.toml', '.ini', '.srt', '.vtt', '.html', '.htm', '.css', '.js') THEN 'text'
			ELSE 'other'
		END)
	END`
}

func (s *Store) fileCursorClause(cursor *types.PageCursor, sort string, order string) (string, []interface{}, error) {
	if cursor == nil {
		return "", nil, nil
	}
	if sort == "added" {
		return s.addedOrderCursorClause(cursor, order)
	}
	if sort == "kind" {
		return s.kindCursorClause(cursor.ID, order, false)
	}
	expr := fileSortExpression(sort)
	key, err := s.cursorKeyForLocation(cursor.ID, sort)
	if err != nil {
		return "", nil, err
	}
	comparison := ">"
	if strings.EqualFold(order, "desc") {
		comparison = "<"
	}
	// The leading inclusive bound is redundant with the OR below but gives the
	// planner a sargable range on the sort-key index. Without it SQLite planned
	// descending name cursors as a full-listing scan and sort (~160ms at 100k
	// files versus <1ms).
	return fmt.Sprintf("AND %s %s= ? AND (%s %s ? OR l.id > ?)", expr, comparison, expr, comparison), []interface{}{key, key, cursor.ID}, nil
}

func (s *Store) cursorKeyForLocation(locationID int64, sort string) (interface{}, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM locations l
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		WHERE l.id = ?
	`, fileSortExpression(sort))
	switch sort {
	case "added", "modified", "size":
		var value int64
		if err := s.QueryRow(query, locationID).Scan(&value); err != nil {
			return nil, err
		}
		return value, nil
	default:
		var value string
		if err := s.QueryRow(query, locationID).Scan(&value); err != nil {
			return nil, err
		}
		return strings.ToLower(value), nil
	}
}

func nullIntPtr(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	out := int(value.Int64)
	return &out
}

func nullFloatPtr(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	out := value.Float64
	return &out
}

func sortOrder(order string) string {
	if strings.EqualFold(order, "desc") {
		return "DESC"
	}
	return "ASC"
}

// GetCountByContentQuery executes a complex query for content hashes and returns their count.
func (s *Store) GetCountByContentQuery(query string, args []interface{}) (int, error) {
	// The subquery returns a list of unique content hashes. We just need to count them.
	finalQuery := fmt.Sprintf(`SELECT COUNT(*) FROM (%s)`, query)

	var count int
	err := s.QueryRow(finalQuery, args...).Scan(&count)
	return count, err
}

// GetLocationCountByContentQuery counts tracked file locations matching a content-hash query.
func (s *Store) GetLocationCountByContentQuery(query string, args []interface{}) (int, error) {
	finalQuery := fmt.Sprintf(`
		WITH result_hashes(hash) AS (%s)
		SELECT COUNT(*)
		FROM locations l
		JOIN result_hashes rh ON l.content_hash = rh.hash
	`, query)
	var count int
	err := s.QueryRow(finalQuery, args...).Scan(&count)
	return count, err
}

// GetCountByLocationQuery counts rows produced by a location-ID query.
func (s *Store) GetCountByLocationQuery(query string, args []interface{}) (int, error) {
	finalQuery := fmt.Sprintf(`SELECT COUNT(*) FROM (%s)`, query)
	var count int
	err := s.QueryRow(finalQuery, args...).Scan(&count)
	return count, err
}

// ExistsByContentQuery executes a complex query and checks for the existence of any match.
func (s *Store) ExistsByContentQuery(query string, args []interface{}) (bool, error) {
	finalQuery := fmt.Sprintf(`SELECT EXISTS (%s)`, query)

	var found bool
	err := s.QueryRow(finalQuery, args...).Scan(&found)
	return found, err
}

// GetHashesByContentQueryTx executes a complex query for content hashes and returns them within a transaction.
func (s *Store) GetHashesByContentQueryTx(q Querier, subQuery string, args []interface{}) ([]string, error) {
	rows, err := q.Query(subQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanStrings(rows)
}

// BatchClearTagsByContentQueryTx removes all tag associations for content matching a subquery.
func (s *Store) BatchClearTagsByContentQueryTx(q Querier, subQuery string, args []interface{}) (int64, error) {
	query := fmt.Sprintf("DELETE FROM content_tags WHERE content_hash IN (%s)", subQuery)
	res, err := q.Exec(query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// BatchAssociateTagsByContentQueryTx associates tags with content matching a subquery.
func (s *Store) BatchAssociateTagsByContentQueryTx(q Querier, subQuery string, args []interface{}, tagIDs []int64) (int64, error) {
	return batchTagIDsByContentQueryTx(
		q,
		subQuery,
		args,
		tagIDs,
		"association",
		"(?)",
		`WITH tag_ids(tag_id) AS (VALUES %s)
			INSERT OR IGNORE INTO content_tags (content_hash, tag_id)
			SELECT selected_hashes.hash, tag_ids.tag_id
			FROM (%s) AS selected_hashes
			CROSS JOIN tag_ids`,
	)
}

// BatchDisassociateTagsByContentQueryTx disassociates tags from content matching a subquery.
func (s *Store) BatchDisassociateTagsByContentQueryTx(q Querier, subQuery string, args []interface{}, tagIDs []int64) (int64, error) {
	return batchTagIDsByContentQueryTx(
		q,
		subQuery,
		args,
		tagIDs,
		"disassociation",
		"?",
		"DELETE FROM content_tags WHERE tag_id IN (%s) AND content_hash IN (%s)",
	)
}

func batchTagIDsByContentQueryTx(
	q Querier,
	subQuery string,
	subQueryArgs []interface{},
	tagIDs []int64,
	operation string,
	valuePlaceholder string,
	queryFormat string,
) (int64, error) {
	if len(tagIDs) == 0 {
		return 0, nil
	}
	if len(subQueryArgs) >= maxVars {
		return 0, fmt.Errorf("content query uses %d bind variables, leaving no room for tag %s", len(subQueryArgs), operation)
	}

	var totalAffected int64
	for placeholders, args := range bindValueBatchesReserved(tagIDs, valuePlaceholder, len(subQueryArgs)) {
		args = append(args, subQueryArgs...)
		res, err := q.Exec(fmt.Sprintf(queryFormat, placeholders, subQuery), args...)
		if err != nil {
			return 0, err
		}
		affected, _ := res.RowsAffected()
		totalAffected += affected
	}

	return totalAffected, nil
}

// RemoveLocationsByContentQueryTx removes locations for content matching a subquery.
// The cleanup_orphan_content_on_delete trigger will handle cleaning up content and tags.
func (s *Store) RemoveLocationsByContentQueryTx(q Querier, subQuery string, args []interface{}) (int64, error) {
	query := fmt.Sprintf("DELETE FROM locations WHERE content_hash IN (%s)", subQuery)
	res, err := q.Exec(query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpdateLocationMetadata updates the size and modtime for a given path.
func (s *Store) UpdateLocationMetadata(path string, size int64, modTime int64) error {
	_, err := s.Exec("UPDATE locations SET size_bytes = ?, mod_time = ? WHERE path = ?", size, modTime, path)
	return err
}

// BatchGetTagCounts retrieves the files_count for a batch of tags.
// Returns a map of the original tag string to its count.
func (s *Store) BatchGetTagCounts(parsedTags []types.ParsedTag) (map[string]int, error) {
	counts := make(map[string]int)
	for placeholders, args := range parsedTagBindBatches(parsedTags) {
		query := `SELECT key, value, files_count FROM tags WHERE (key, value) IN (` + placeholders + `)`
		rows, err := s.Query(query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var key, value string
			var count int
			if err := rows.Scan(&key, &value, &count); err != nil {
				rows.Close()
				return nil, err
			}
			counts[parsedTagString(types.ParsedTag{Key: key, Value: value})] = count
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return counts, nil
}

// TransferTagsAndRehashLocation transactionally updates a location to a new content hash,
// moving all tags from the old hash to the new one.
func (s *Store) TransferTagsAndRehashLocation(oldHash, newHash string, newLoc types.LocationInfo) error {
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 1. Check if the new hash represents existing content.
	var dummy int
	err = tx.QueryRow("SELECT 1 FROM contents WHERE hash = ? LIMIT 1", newHash).Scan(&dummy)
	newContentExists := err == nil
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("failed to check for new content existence: %w", err)
	}

	if newContentExists {
		// The new content is a duplicate of something else. Merge tags from the old content into it.
		_, err := tx.Exec(`
            INSERT OR IGNORE INTO content_tags (content_hash, tag_id)
            SELECT ?, tag_id FROM content_tags WHERE content_hash = ?`, newHash, oldHash)
		if err != nil {
			return fmt.Errorf("failed to merge tags to existing content: %w", err)
		}
	} else {
		// This is brand new content. Insert it and re-assign all tags from the old content.
		if _, err := tx.Exec("INSERT INTO contents (hash) VALUES (?)", newHash); err != nil {
			return fmt.Errorf("failed to insert new content: %w", err)
		}
		if _, err := tx.Exec("UPDATE content_tags SET content_hash = ? WHERE content_hash = ?", newHash, oldHash); err != nil {
			return fmt.Errorf("failed to reassign tags: %w", err)
		}
	}

	// 2. Update the location record to point to the new hash and metadata.
	// The triggers will handle updating the tags_cache.
	_, err = tx.Exec(`
        UPDATE locations SET content_hash = ?, size_bytes = ?, mod_time = ?, extension = ?
        WHERE path = ?`, newHash, newLoc.Size, newLoc.ModTime, newLoc.Extension, newLoc.Path)
	if err != nil {
		return fmt.Errorf("failed to update location record: %w", err)
	}

	// 3. Delete the old, now-obsolete content record.
	// This will cascade-delete its (now empty or merged) tag associations from content_tags.
	if _, err := tx.Exec("DELETE FROM contents WHERE hash = ?", oldHash); err != nil {
		return fmt.Errorf("failed to delete old content record: %w", err)
	}

	return tx.Commit()
}

// formatTag is a helper to format a ParsedTag back to a string for display in errors.
func formatTag(tag types.ParsedTag) string {
	if tag.Value == "" {
		return tag.Key
	}
	return tag.Key + ":" + tag.Value
}

// RenameTag atomically renames a tag. It will return an error if the old tag
// name does not exist. If another tag has the new name, the old tag is merged
// into it with merge, and it is an error otherwise.
// It also handles updating the tags_cache for all affected files, and rewrites
// the queries of saved searches with renameIn. That learns whether the namespaces
// named like the old and the new tag have tags of their own.
func (s *Store) RenameTag(oldTag, newTag types.ParsedTag, merge bool, renameIn func(query string, oldNamespace, newNamespace bool) string) error {
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 1. Find old tag ID.
	var oldTagID int64
	err = tx.QueryRow("SELECT id FROM tags WHERE key = ? AND value = ?", oldTag.Key, oldTag.Value).Scan(&oldTagID)
	if err == sql.ErrNoRows {
		return fmt.Errorf("tag '%s' %w", formatTag(oldTag), types.ErrTagNotFound)
	}
	if err != nil {
		return fmt.Errorf("failed to find old tag: %w", err)
	}

	// 2. Check if new tag already exists. Names ignore case, so a tag whose new
	// name only differs in case finds itself. That is not a merge.
	var newTagID int64
	err = tx.QueryRow("SELECT id FROM tags WHERE key = ? AND value = ?", newTag.Key, newTag.Value).Scan(&newTagID)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("failed to check for new tag existence: %w", err)
	}
	if err == nil && newTagID != oldTagID {
		if !merge {
			return fmt.Errorf("tag '%s' %w", formatTag(newTag), types.ErrTagExists)
		}
		if err := mergeTagTx(tx, oldTagID, newTagID); err != nil {
			return err
		}
		if err := renameTagInSavedSearchesTx(tx, oldTag, newTag, renameIn); err != nil {
			return err
		}
		return tx.Commit()
	}

	// 3. Update the tag.
	_, err = tx.Exec("UPDATE tags SET key = ?, value = ? WHERE id = ?", newTag.Key, newTag.Value, oldTagID)
	if err != nil {
		// This could be a UNIQUE constraint violation if there's a race condition,
		// though the initial check should prevent it.
		return fmt.Errorf("failed to update tag: %w", err)
	}

	// 4. Invalidate and rebuild the tags_cache for all affected content.
	// We update the cache on all `locations` records whose `content_hash`
	// is associated with the renamed tag.
	rebuildCacheQuery := `
        UPDATE locations
        SET tags_cache = (
            SELECT IFNULL(GROUP_CONCAT(tag_str, ' '), '')
            FROM (
                     SELECT CASE WHEN t.value = '' THEN t.key ELSE t.key || ':' || t.value END AS tag_str
                     FROM tags t
                              JOIN content_tags ct ON t.id = ct.tag_id
                     WHERE ct.content_hash = locations.content_hash
                     ORDER BY t.key, t.value
                 )
        )
        WHERE content_hash IN (SELECT content_hash FROM content_tags WHERE tag_id = ?)`

	_, err = tx.Exec(rebuildCacheQuery, oldTagID)
	if err != nil {
		return fmt.Errorf("failed to update tags cache for affected files: %w", err)
	}

	if err := renameTagInSavedSearchesTx(tx, oldTag, newTag, renameIn); err != nil {
		return err
	}
	return tx.Commit()
}

// renameTagInSavedSearchesTx rewrites the saved searches of all users once the
// tag has its new name.
func renameTagInSavedSearchesTx(tx *Tx, oldTag, newTag types.ParsedTag, renameIn func(query string, oldNamespace, newNamespace bool) string) error {
	var oldNamespace, newNamespace bool
	if err := tx.QueryRow(`SELECT
		EXISTS (SELECT 1 FROM tags WHERE key = ? AND value != ''),
		EXISTS (SELECT 1 FROM tags WHERE key = ? AND value != '')`, oldTag.Key, newTag.Key).Scan(&oldNamespace, &newNamespace); err != nil {
		return fmt.Errorf("failed to look up namespaces of the renamed tag: %w", err)
	}
	rows, err := tx.Query(`SELECT id, query FROM saved_searches`)
	if err != nil {
		return fmt.Errorf("failed to read saved searches: %w", err)
	}
	defer rows.Close()
	changed := make(map[string]string)
	for rows.Next() {
		var id, query string
		if err := rows.Scan(&id, &query); err != nil {
			return fmt.Errorf("failed to read saved searches: %w", err)
		}
		if renamed := renameIn(query, oldNamespace, newNamespace); renamed != query {
			changed[id] = renamed
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to read saved searches: %w", err)
	}
	rows.Close()
	for id, query := range changed {
		if _, err := tx.Exec(`UPDATE saved_searches SET query = ? WHERE id = ?`, query, id); err != nil {
			return fmt.Errorf("failed to update saved search: %w", err)
		}
	}
	return nil
}

// mergeTagTx gives every file of one tag another tag instead. The triggers on
// content_tags keep the counts and tags_cache up to date.
func mergeTagTx(q Querier, fromID, intoID int64) error {
	if _, err := q.Exec(`
		INSERT OR IGNORE INTO content_tags (content_hash, tag_id)
		SELECT content_hash, ? FROM content_tags WHERE tag_id = ?`, intoID, fromID); err != nil {
		return fmt.Errorf("failed to add the tag that is merged into: %w", err)
	}
	// The triggers need the tag to still exist here. They remove it with its last file.
	if _, err := q.Exec("DELETE FROM content_tags WHERE tag_id = ?", fromID); err != nil {
		return fmt.Errorf("failed to remove the merged tag from files: %w", err)
	}
	if _, err := q.Exec("DELETE FROM tags WHERE id = ?", fromID); err != nil {
		return fmt.Errorf("failed to remove the merged tag: %w", err)
	}
	return nil
}

// ListAllPublicFileIDs returns stable public API identifiers without materializing full file metadata.
func (s *Store) ListAllPublicFileIDs() ([]string, error) {
	rows, err := s.Query("SELECT public_id FROM locations WHERE public_id IS NOT NULL AND public_id <> '' ORDER BY public_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanStringsInto(rows, []string{})
}

// GetPublicFileIDsByLocationQuery executes a location-ID subquery and projects only public IDs.
func (s *Store) GetPublicFileIDsByLocationQuery(query string, args []interface{}) ([]string, error) {
	finalQuery := fmt.Sprintf(`
		WITH result_locations(id) AS (%s)
		SELECT l.public_id
		FROM locations l
		JOIN result_locations rl ON l.id = rl.id
		WHERE l.public_id IS NOT NULL AND l.public_id <> ''
		ORDER BY l.public_id`, query)
	rows, err := s.Query(finalQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanStringsInto(rows, []string{})
}

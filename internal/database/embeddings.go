package database

import (
	"database/sql"
	"strings"

	"gooru.local/types"
)

// Kinds that have a thumbnail to look at.
const embeddableLocation = `l.sort_kind IN ('photo', 'gif', 'video', 'comic')`

// ListPendingEmbeddings returns one location of each content that the model has
// not looked at, newest first.
func (s *Store) ListPendingEmbeddings(model string, limit int) ([]types.FileInfo, error) {
	return s.scanFileInfos(`SELECT `+fileInfoColumns()+`
		FROM locations l
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		WHERE l.id IN (
			SELECT max(l.id) FROM locations l
			WHERE `+embeddableLocation+` AND NOT EXISTS (
				SELECT 1 FROM content_embeddings e WHERE e.content_hash = l.content_hash AND e.model = ?
			)
			GROUP BY l.content_hash ORDER BY 1 DESC LIMIT ?
		)
		ORDER BY l.id DESC`, model, limit)
}

// CountEmbeddings returns how many contents the model can look at, and how many
// of them it has.
func (s *Store) CountEmbeddings(model string) (total, done int, err error) {
	err = s.QueryRow(`SELECT count(*), count(e.content_hash) FROM (
			SELECT DISTINCT l.content_hash AS hash FROM locations l WHERE `+embeddableLocation+`
		) c LEFT JOIN content_embeddings e ON e.content_hash = c.hash AND e.model = ?`, model).Scan(&total, &done)
	return total, done, err
}

// PutEmbedding stores the vector of a content, or that it has none. It does
// nothing if the content is no longer in the library.
func (s *Store) PutEmbedding(hash, model string, vector []byte) error {
	_, err := s.Exec(`INSERT OR REPLACE INTO content_embeddings (content_hash, model, vector)
		SELECT hash, ?, ? FROM contents WHERE hash = ?`, model, vector, hash)
	return err
}

// ForgetUnreadableEmbeddings makes contents without a vector pending again.
func (s *Store) ForgetUnreadableEmbeddings() error {
	_, err := s.Exec(`DELETE FROM content_embeddings WHERE vector IS NULL`)
	return err
}

// DeleteEmbeddings forgets what all models have learned.
func (s *Store) DeleteEmbeddings() error {
	_, err := s.Exec(`DELETE FROM content_embeddings`)
	return err
}

// ReadEmbeddings calls add for each vector of the model written after id.
func (s *Store) ReadEmbeddings(model string, after int64, add func(id int64, hash string, vector []byte)) error {
	rows, err := s.Query(`SELECT id, content_hash, vector FROM content_embeddings
		WHERE id > ? AND model = ? AND vector IS NOT NULL ORDER BY id`, after, model)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var hash string
		var vector sql.RawBytes
		if err := rows.Scan(&id, &hash, &vector); err != nil {
			return err
		}
		add(id, hash, vector)
	}
	return rows.Err()
}

// ReadLocationContents calls add for each location the query matches, or for
// all if it is empty.
func (s *Store) ReadLocationContents(query string, args []any, add func(id int64, hash string)) error {
	where := ""
	if query != "" {
		where = ` WHERE id IN (` + query + `)`
	}
	rows, err := s.Query(`SELECT id, content_hash FROM locations`+where, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var hash string
		if err := rows.Scan(&id, &hash); err != nil {
			return err
		}
		add(id, hash)
	}
	return rows.Err()
}

// GetFileInfosByLocationIDs returns the files in the order of ids, without
// those that no longer exist.
func (s *Store) GetFileInfosByLocationIDs(ids []int64) ([]types.FileInfo, error) {
	byID := make(map[int64]types.FileInfo, len(ids))
	for start := 0; start < len(ids); start += 500 {
		batch := ids[start:min(start+500, len(ids))]
		args := make([]any, len(batch))
		for i, id := range batch {
			args[i] = id
		}
		files, err := s.scanFileInfos(`SELECT `+fileInfoColumns()+` FROM locations l
			LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
			WHERE l.id IN (?`+strings.Repeat(", ?", len(batch)-1)+`)`, args...)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			byID[file.ID] = file
		}
	}
	files := make([]types.FileInfo, 0, len(ids))
	for _, id := range ids {
		if file, ok := byID[id]; ok {
			files = append(files, file)
		}
	}
	return files, nil
}

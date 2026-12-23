package database

import (
	"database/sql"
	"errors"
	"strings"

	"gooru.local/types"
)

const (
	// popularTags is how many of the most used tags are tried first.
	popularTags = 2000
	// manyMatches is the number of matches from which that is worth it. Fewer
	// are read and sorted faster than the most used tags are checked.
	manyMatches = 1000
)

// popularTagFloor returns a count that only the most used tags are above, and
// false if there are too few tags to bother.
func (s *Store) popularTagFloor() (int, bool, error) {
	var floor int
	err := s.QueryRow(`SELECT files_count FROM tags ORDER BY files_count DESC LIMIT 1 OFFSET ?`, popularTags).Scan(&floor)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return floor, err == nil, err
}

// popularSuggestions answers a query that takes the floor as its first argument
// and the limit as its last. All tags left out are used less than those found,
// so a full list is the same as from all tags. Otherwise ok is false.
func (s *Store) popularSuggestions(limit int, query string, args ...interface{}) (tags []types.TagWithCount, ok bool, err error) {
	floor, ok, err := s.popularTagFloor()
	if err != nil || !ok {
		return nil, false, err
	}
	rows, err := s.Query(query, append(append([]interface{}{floor}, args...), limit)...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	tags, err = scanTagWithCounts(rows)
	return tags, err == nil && len(tags) == limit, err
}

// hasMany reports whether a query for single rows finds many.
func (s *Store) hasMany(query string, args ...interface{}) (bool, error) {
	var count int
	err := s.QueryRow(`SELECT COUNT(*) FROM (`+query+` LIMIT ?)`, append(args, manyMatches)...).Scan(&count)
	return count == manyMatches, err
}

// popularTagSuggestions finds tags of which any part starts with the prefix,
// leaving out those of the unlisted keys.
func (s *Store) popularTagSuggestions(prefix string, limit int, unlisted []string) ([]types.TagWithCount, bool, error) {
	like := prefix + "%"
	if many, err := s.hasMany(`SELECT 1 FROM tag_completion_components WHERE component LIKE ?`, like); err != nil || !many {
		return nil, false, err
	}
	return s.popularSuggestions(limit, `
		SELECT tag_str, files_count FROM (
			SELECT k.key AS tag_str, k.files_count FROM tag_key_counts k
			WHERE k.files_count > ?1 AND (k.key LIKE ?2 OR EXISTS (
				SELECT 1 FROM tags t JOIN tag_completion_components c ON c.tag_id = t.id
				WHERE t.key = k.key AND t.value = '' AND t.files_count > 0 AND c.component LIKE ?2
			))
			UNION ALL
			SELECT t.key || ':' || t.value AS tag_str, t.files_count FROM tags t
			WHERE t.files_count > ?1 AND t.value != '' AND t.key NOT IN (SELECT value FROM json_each(?3)) AND (t.key LIKE ?2 OR EXISTS (
				SELECT 1 FROM tag_completion_components c WHERE c.tag_id = t.id AND c.component LIKE ?2
			))
		)
		ORDER BY files_count DESC, tag_str ASC
		LIMIT ?4
	`, like, jsonList(unlisted))
}

// popularTagValueSuggestions finds tags of a namespace whose value, or with
// anyPart a part of it, starts with the prefix. The plus keeps SQLite from
// reading the whole namespace.
func (s *Store) popularTagValueSuggestions(namespace, valuePrefix string, anyPart bool, limit int) ([]types.TagWithCount, bool, error) {
	like := valuePrefix + "%"
	if many, err := s.hasMany(`SELECT 1 FROM tags WHERE key = ? AND value != '' AND value LIKE ?`, namespace, like); err != nil || !many {
		return nil, false, err
	}
	return s.popularSuggestions(limit, `
		SELECT key || ':' || value AS tag_str, files_count FROM tags
		WHERE files_count > ?1 AND value != '' AND +key = ?2
		  AND (value LIKE ?3 OR ?4 AND instr(lower('_' || replace(value, ':', '_')), '_' || lower(?5)) > 0)
		ORDER BY files_count DESC, tag_str ASC
		LIMIT ?6
	`, namespace, like, anyPart, valuePrefix)
}

// wildcardKeyPrefix returns what the key of every "key:value" that matches the
// LIKE pattern starts with.
func wildcardKeyPrefix(pattern string) string {
	literal := pattern[:strings.IndexAny(pattern, "%_")]
	key, _, _ := strings.Cut(literal, ":")
	return key
}

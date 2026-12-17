package database

import (
	"database/sql"
	"strings"
	"testing"
)

// assertSortKindMatchesDerivation compares the materialized column with the
// live expression it replaces for sorting.
func assertSortKindMatchesDerivation(t *testing.T, db *sql.DB, step string) {
	t.Helper()
	rows, err := db.Query(`
		SELECT l.path, l.sort_kind, lower(` + fileKindExpression() + `)
		FROM locations l
		LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
		ORDER BY l.path`)
	if err != nil {
		t.Fatalf("%s: %v", step, err)
	}
	defer rows.Close()
	for rows.Next() {
		var path, stored, derived string
		if err := rows.Scan(&path, &stored, &derived); err != nil {
			t.Fatal(err)
		}
		if stored != derived {
			t.Errorf("%s: %s sort_kind=%q, derived kind=%q", step, path, stored, derived)
		}
	}
}

func TestSortKindTracksExtensionAndMediaMetadata(t *testing.T) {
	db := migratedPerformanceDB(t)
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec(`INSERT INTO contents(hash) VALUES ('a'), ('b'), ('c'), ('d')`)
	insert := func(hash, path, ext string) {
		exec(`INSERT INTO locations(content_hash, path, size_bytes, mod_time, extension, public_id) VALUES (?, ?, 1, 1, ?, ?)`, hash, path, ext, "file_"+path)
	}
	insert("a", "/a.JPG", ".JPG")
	insert("b", "/b.mp4", ".mp4")
	insert("c", "/c.cbz", ".cbz")
	insert("d", "/d.bin", ".bin")
	insert("a", "/a-copy.png", ".png") // duplicate content, different extension
	assertSortKindMatchesDerivation(t, db, "after insert")

	exec(`INSERT INTO media_metadata(content_hash, media_kind, mime_type) VALUES ('a', 'GIF', 'image/gif')`)
	exec(`INSERT INTO media_metadata(content_hash, media_kind, mime_type) VALUES ('c', 'photo', 'image/jpeg')`)
	assertSortKindMatchesDerivation(t, db, "after metadata insert")

	exec(`INSERT INTO media_metadata(content_hash, media_kind, mime_type) VALUES ('a', 'video', 'video/mp4')
		ON CONFLICT(content_hash) DO UPDATE SET media_kind = excluded.media_kind`)
	assertSortKindMatchesDerivation(t, db, "after metadata upsert")

	exec(`UPDATE locations SET extension = '.cbz', path = '/d.cbz' WHERE path = '/d.bin'`)
	exec(`UPDATE locations SET content_hash = 'a' WHERE path = '/b.mp4'`)
	assertSortKindMatchesDerivation(t, db, "after location identity update")

	exec(`DELETE FROM media_metadata WHERE content_hash = 'a'`)
	assertSortKindMatchesDerivation(t, db, "after metadata delete")
}

func TestKindSortUsesMaterializedIndexInBothDirections(t *testing.T) {
	db := migratedPerformanceDB(t)
	defer db.Close()
	cases := []struct {
		name, cursor, order string
	}{
		{"asc", "AND " + kindAscKey + " > ?", kindSortClause("asc")},
		{"asc reverse", "AND " + kindAscKey + " < ?", reverseKindSortClause("asc")},
		{"desc", "AND " + kindDescKey + " < ?", kindSortClause("desc")},
		{"desc reverse", "AND " + kindDescKey + " > ?", reverseKindSortClause("desc")},
		{"asc first page", "", kindSortClause("asc")},
		{"desc first page", "", kindSortClause("desc")},
	}
	for _, c := range cases {
		args := []any{}
		if c.cursor != "" {
			args = append(args, "photo\x01000")
		}
		plan := explainPlan(t, db, `
			SELECT l.id FROM locations l
			LEFT JOIN media_metadata mm ON mm.content_hash = l.content_hash
			WHERE 1=1 `+c.cursor+`
			ORDER BY `+c.order+` LIMIT 61`, args...)
		if strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("kind %s listing sorts instead of walking an index:\n%s", c.name, plan)
		}
		if !strings.Contains(plan, "idx_locations_kind_key") {
			t.Fatalf("kind %s listing does not use a sort_kind index:\n%s", c.name, plan)
		}
	}
}

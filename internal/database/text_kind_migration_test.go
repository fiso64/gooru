package database

import (
	"path/filepath"
	"testing"
)

func TestTextKindMigrationConvertsExistingFiles(t *testing.T) {
	db := migratedPerformanceDB(t)
	defer db.Close()
	run := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	apply := func(name string) {
		t.Helper()
		script, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		run(string(script))
	}

	apply("046_text_kind.down.sql")
	run(`INSERT INTO contents(hash) VALUES ('a'), ('b'), ('c'), ('d')`)
	for hash, name := range map[string]string{"a": "/a.md", "b": "/b.TXT", "c": "/c.zip", "d": "/d.jpg"} {
		if _, err := db.Exec(`INSERT INTO locations(content_hash, path, size_bytes, mod_time, extension, public_id) VALUES (?, ?, 1, 1, ?, ?)`,
			hash, name, filepath.Ext(name), "file_"+hash); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO media_metadata(content_hash, media_kind, mime_type) VALUES
		('a', 'other', 'text/markdown; charset=utf-8'), ('c', 'other', 'application/zip')`)
	run(`INSERT INTO tags(id, key, value) VALUES (1, 'topic', 'x')`)
	run(`INSERT INTO content_tags(content_hash, tag_id) VALUES ('a', 1), ('b', 1), ('c', 1)`)

	check := func(step string, wantText, wantOther int) {
		t.Helper()
		for _, table := range []struct {
			query       string
			text, other int
		}{
			{`SELECT coalesce(sum(files_count), 0) FROM kind_counts WHERE kind = ?`, wantText, wantOther},
			{`SELECT coalesce(sum(files_count), 0) FROM tag_kind_counts WHERE kind = ?`, wantText, wantOther},
			{`SELECT coalesce(sum(files_count), 0) FROM tag_key_kind_counts WHERE kind = ?`, wantText, wantOther},
			{`SELECT count(*) FROM locations WHERE sort_kind = ?`, wantText, wantOther},
		} {
			for kind, want := range map[string]int{"text": table.text, "other": table.other} {
				var got int
				if err := db.QueryRow(table.query, kind).Scan(&got); err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("%s: %q for %s = %d, want %d", step, table.query, kind, got, want)
				}
			}
		}
	}
	check("before", 0, 3)
	apply("046_text_kind.up.sql")
	check("after", 2, 1)
	assertSortKindMatchesDerivation(t, db, "after")

	run(`DELETE FROM media_metadata WHERE content_hash = 'a'`)
	run(`DELETE FROM locations WHERE content_hash = 'b'`)
	check("after removing a file", 1, 1)
}

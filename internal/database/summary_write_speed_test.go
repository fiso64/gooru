package database

import (
	"strings"
	"testing"
)

func TestSummaryTriggersFindEmptyRowsThroughIndexes(t *testing.T) {
	db := migratedPerformanceDB(t)
	defer db.Close()
	for _, table := range []string{"tag_kind_counts", "tag_key_kind_counts"} {
		var id, parent, unused int
		var detail string
		if err := db.QueryRow(`EXPLAIN QUERY PLAN DELETE FROM `+table+` WHERE files_count <= 0`).Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(detail, "idx_"+table+"_empty") {
			t.Errorf("%s: plan = %s", table, detail)
		}
	}
}

func TestTagRenameKeepsNamespaceCounts(t *testing.T) {
	db := migratedPerformanceDB(t)
	defer db.Close()
	run := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO contents(hash) VALUES ('a'), ('b')`)
	run(`INSERT INTO locations(content_hash, path, size_bytes, mod_time, extension, public_id) VALUES
		('a', '/a.jpg', 1, 1, '.jpg', 'file_a'), ('b', '/b.mp4', 1, 1, '.mp4', 'file_b')`)
	run(`INSERT INTO tags(id, key, value) VALUES (1, 'artist', 'x'), (2, 'artist', 'y'), (3, 'car', '')`)
	run(`INSERT INTO content_tags(content_hash, tag_id) VALUES ('a', 1), ('a', 2), ('b', 2), ('a', 3)`)

	check := func(step string, want string) {
		t.Helper()
		var got string
		if err := db.QueryRow(`SELECT group_concat(line, ' ') FROM (
			SELECT 'k:' || key || '=' || files_count AS line FROM tag_key_counts WHERE files_count > 0
			UNION ALL SELECT 'n:' || key || '=' || files_count FROM tag_namespace_counts WHERE files_count > 0
			UNION ALL SELECT 'f:' || key || '/' || kind || '=' || files_count FROM tag_key_kind_counts WHERE files_count > 0
			ORDER BY line)`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: counts = %s, want %s", step, got, want)
		}
	}
	const start = "f:artist/photo=1 f:artist/video=1 f:car/photo=1 k:artist=2 k:car=1 n:artist=2"
	check("start", start)
	run(`UPDATE tags SET value = 'z' WHERE id = 1`)
	check("new value", start)
	run(`UPDATE tags SET key = 'artist', value = 'car' WHERE id = 3`)
	check("into a namespace", "f:artist/photo=1 f:artist/video=1 k:artist=2 n:artist=2")
	run(`UPDATE tags SET key = 'painter' WHERE id = 2`)
	check("other namespace", "f:artist/photo=1 f:painter/photo=1 f:painter/video=1 k:artist=1 k:painter=2 n:artist=1 n:painter=2")
	run(`DELETE FROM content_tags WHERE content_hash = 'a' AND tag_id = 1`)
	check("one of two tags removed", "f:artist/photo=1 f:painter/photo=1 f:painter/video=1 k:artist=1 k:painter=2 n:artist=1 n:painter=2")
	run(`DELETE FROM content_tags WHERE content_hash = 'a'`)
	check("all tags removed", "f:painter/video=1 k:painter=1 n:painter=1")
}

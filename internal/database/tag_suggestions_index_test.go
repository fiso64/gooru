package database

import (
	"database/sql"
	"fmt"
	"io"
	"log"
	"sort"
	"strings"
	"testing"

	"gooru.local/types"
)

func TestListTagSuggestionsPreservesPrefixSemantics(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	store := &Store{DB: db, logger: log.New(io.Discard, "", 0)}

	for _, item := range []struct {
		key   string
		value string
		count int
	}{
		{key: "article", value: "", count: 9},
		{key: "artist", value: "alice", count: 7},
		{key: "artist", value: "bob", count: 3},
		{key: "artwork", value: "modern", count: 5},
		{key: "series", value: "artist", count: 99},
	} {
		if _, err := db.Exec(`INSERT INTO tags (key, value, files_count) VALUES (?, ?, ?)`, item.key, item.value, item.count); err != nil {
			t.Fatal(err)
		}
	}

	items, err := store.ListTagSuggestions("ArT", 20)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(items))
	for _, item := range items {
		got = append(got, item.Tag)
	}
	want := []string{"series:artist", "article", "artist:alice", "artwork:modern", "artist:bob"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("ListTagSuggestions(ArT) = %v, want %v", got, want)
	}

	items, err = store.ListTagSuggestions("artist:a", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Tag != "artist:alice" || items[0].Count != 7 {
		t.Fatalf("ListTagSuggestions(artist:a) = %#v, want artist:alice count 7", items)
	}
}

func TestListTagSuggestionsPreservesWildcardCompatibility(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	store := &Store{DB: db, logger: log.New(io.Discard, "", 0)}

	if _, err := db.Exec(`INSERT INTO tags (key, value, files_count) VALUES ('artist', 'alice', 7)`); err != nil {
		t.Fatal(err)
	}
	items, err := store.ListTagSuggestions("%ice", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Tag != "artist:alice" {
		t.Fatalf("ListTagSuggestions(%%ice) = %#v, want artist:alice", items)
	}
}

func TestTagSuggestionPrefixPlansUseTagKeyIndex(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := RunMigrations(db); err != nil {
		t.Fatal(err)
	}

	assertSearchPlan := func(query string, args ...any) {
		t.Helper()
		rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var details []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			details = append(details, detail)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		plan := strings.ToLower(strings.Join(details, "\n"))
		if strings.Contains(plan, "scan tags") {
			t.Fatalf("tag suggestion plan scans the full tags table:\n%s", plan)
		}
		if !strings.Contains(plan, "search tags") || !strings.Contains(plan, "sqlite_autoindex_tags_1") {
			t.Fatalf("tag suggestion plan does not range-search the key/value index:\n%s", plan)
		}
	}

	assertSearchPlan(`
		SELECT CASE WHEN value = '' THEN key ELSE key || ':' || value END AS tag_str, files_count
		FROM tags
		WHERE key LIKE ?
		ORDER BY files_count DESC, tag_str ASC
		LIMIT ?`, "art%", 20)

	assertSearchPlan(`
		SELECT CASE WHEN value = '' THEN key ELSE key || ':' || value END AS tag_str, files_count
		FROM tags
		WHERE key = ? AND value LIKE ?
		ORDER BY files_count DESC, tag_str ASC
		LIMIT ?`, "artist", "a%", 20)
}

func TestComponentCompletionRegression(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	store := &Store{DB: db, logger: log.New(io.Discard, "", 0)}
	result, err := db.Exec("INSERT INTO tags(key, value, files_count) VALUES('test_name', 'value_more', 1)")
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	check := func(prefix, want string) {
		t.Helper()
		items, err := store.ListTagSuggestions(prefix, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || items[0].Tag != want {
			t.Fatalf("prefix %q: %+v, want %q", prefix, items, want)
		}
	}
	for _, prefix := range []string{"test", "name", "val", "more", "MORE"} {
		check(prefix, "test_name:value_more")
	}
	// A qualified value can start at a component boundary after '_'.
	qualified, err := store.ListTagValueSuggestions("test_name", "more", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(qualified) != 1 || qualified[0].Tag != "test_name:value_more" {
		t.Fatalf("qualified value component not suggested: %+v", qualified)
	}
	// The namespace/key component must not count as a value match.
	keyOnly, err := store.ListTagValueSuggestions("test_name", "name", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keyOnly) != 0 {
		t.Fatalf("namespace component leaked into qualified value suggestions: %+v", keyOnly)
	}
	if _, err := db.Exec("UPDATE tags SET value = 'changed_piece' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	check("piece", "test_name:changed_piece")
	old, err := store.ListTagSuggestions("val", 10)
	if err != nil || len(old) != 0 {
		t.Fatalf("renamed tag remained in component index: %+v / %v", old, err)
	}
	if _, err := db.Exec("DELETE FROM tags WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	old, err = store.ListTagSuggestions("piece", 10)
	if err != nil || len(old) != 0 {
		t.Fatalf("deleted tag remained in component index: %+v / %v", old, err)
	}
}

func TestTagComponentPrefixLookupUsesIndex(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query("EXPLAIN QUERY PLAN SELECT tag_id FROM tag_completion_components WHERE component LIKE ?", "val%")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var details []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	plan := strings.ToLower(strings.Join(details, "\n"))
	if !strings.Contains(plan, "search tag_completion_components using covering index idx_tag_completion_component_prefix") {
		t.Fatalf("component prefix lookup does not use the index: %s", plan)
	}
}

func TestSuggestionsInALargeLibraryMatchACompleteSearch(t *testing.T) {
	db := migratedPerformanceDB(t)
	defer db.Close()
	store := &Store{DB: db, logger: log.New(io.Discard, "", 0)}

	parts := []string{"art", "arch", "blue", "cat", "car", "dog", "ant", "sky"}
	namespaces := []string{"", "", "artist", "series"}
	type tag struct {
		key, value string
		count      int
	}
	var tags []tag
	keyCounts := map[string]int{}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6000; i++ {
		name := fmt.Sprintf("%s_%s%d", parts[i%8], parts[(i/8)%8], i)
		// Few different counts, so that many tags share one.
		item := tag{key: name, count: 1 + 3000/(i+1) + i%3}
		if namespace := namespaces[(i/3)%4]; namespace != "" {
			item.key, item.value = namespace, name
		}
		if _, err := tx.Exec(`INSERT INTO tags (key, value, files_count) VALUES (?, ?, ?)`, item.key, item.value, item.count); err != nil {
			t.Fatal(err)
		}
		tags = append(tags, item)
		keyCounts[item.key] = max(keyCounts[item.key], item.count)
	}
	for key, count := range keyCounts {
		if _, err := tx.Exec(`INSERT INTO tag_key_counts (key, files_count) VALUES (?, ?)`, key, count); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	hasPart := func(name, prefix string) bool {
		return strings.Contains("_"+strings.ReplaceAll(name, ":", "_"), "_"+prefix)
	}
	complete := func(found map[string]int) string {
		names := make([]string, 0, len(found))
		for name := range found {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			if found[names[i]] != found[names[j]] {
				return found[names[i]] > found[names[j]]
			}
			return names[i] < names[j]
		})
		return strings.Join(names[:min(20, len(names))], " ")
	}
	names := func(items []types.TagWithCount, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(items))
		for i, item := range items {
			got[i] = item.Tag
		}
		return strings.Join(got, " ")
	}

	popular := 0
	for _, prefix := range []string{"a", "ar", "art", "artist", "c", "blue", "blue1", "s", "sky59"} {
		found := map[string]int{}
		for key, count := range keyCounts {
			if strings.HasPrefix(key, prefix) {
				found[key] = count
			}
		}
		for _, item := range tags {
			if item.value == "" && hasPart(item.key, prefix) {
				found[item.key] = item.count
			} else if item.value != "" && hasPart(item.key+":"+item.value, prefix) {
				found[item.key+":"+item.value] = item.count
			}
		}
		if got, want := names(store.ListTagSuggestions(prefix, 20)), complete(found); got != want {
			t.Errorf("%q:\n got %s\nwant %s", prefix, got, want)
		}
		if _, ok, _ := store.popularTagSuggestions(prefix, 20, nil); ok {
			popular++
		}
	}
	if popular == 0 {
		t.Error("no prefix was answered from the most used tags")
	}
	for _, prefix := range []string{"", "a", "cat", "blue1"} {
		found := map[string]int{}
		for _, item := range tags {
			if item.key == "artist" && hasPart(item.value, prefix) {
				found["artist:"+item.value] = item.count
			}
		}
		if got, want := names(store.ListTagValueSuggestions("artist", prefix, 20)), complete(found); got != want {
			t.Errorf("artist:%q:\n got %s\nwant %s", prefix, got, want)
		}
	}
}

func TestWildcardSuggestionsLookUpKeys(t *testing.T) {
	for pattern, want := range map[string]string{"long_h": "long", "%a": "", "artist:ka_r": "artist", "a%b_c": "a"} {
		if got := wildcardKeyPrefix(pattern); got != want {
			t.Errorf("wildcardKeyPrefix(%q) = %q, want %q", pattern, got, want)
		}
	}
}

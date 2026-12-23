package query

import (
	"strings"
	"testing"
)

func TestBuildLocationsKindSkipsTheIndexOnlyForCommonKinds(t *testing.T) {
	expr, err := Parse("type:Photo")
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		counts map[string]int
		common bool
	}{
		"unknown": {nil, false},
		"rare":    {map[string]int{AllFiles: 1000, "type:photo": 10}, false},
		"common":  {map[string]int{AllFiles: 1000, "type:photo": 900}, true},
	} {
		query, args := BuildLocations(expr, test.counts)
		if got := strings.Contains(query, "+l.sort_kind"); got != test.common {
			t.Errorf("%s: query = %s", name, query)
		}
		if len(args) != 1 || args[0] != "Photo" {
			t.Errorf("%s: args = %#v", name, args)
		}
	}
}

func TestBuildLocationsKeyWideTagReadsEveryFileOnlyForCommonListings(t *testing.T) {
	counts := map[string]int{AllFiles: 1000, "rare": 10, "common": 500, "other": 500}
	for expression, want := range map[string]int{
		"common":                 1,
		"rare":                   0,
		"common -other":          1,
		"common other":           1,
		"common | other":         0,
		"(common | rare) -other": 0,
		"type:photo -common":     0,
		"(common)":               1,
	} {
		expr, err := Parse(expression)
		if err != nil {
			t.Fatal(err)
		}
		query, _ := BuildLocations(expr, counts)
		if got := strings.Count(query, "WHERE EXISTS"); got != want {
			t.Errorf("%q checks every file %d times, want %d: %s", expression, got, want, query)
		}
	}
}

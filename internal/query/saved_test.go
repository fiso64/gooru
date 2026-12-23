package query

import (
	"errors"
	"strings"
	"testing"
)

func TestExpandSavedSearchesPreservesGrouping(t *testing.T) {
	ast, err := Parse("@saved:search1 tag3")
	if err != nil {
		t.Fatal(err)
	}
	err = ExpandSavedSearches(ast, func(name string) (string, error) {
		if name != "search1" {
			return "", errors.New("not found")
		}
		return "tag1 | tag2", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := Format(ast)
	if got != `("tag1" | "tag2") "tag3"` {
		t.Fatalf("unexpected expansion: %s", got)
	}
	roundTrip, err := Parse(got)
	if err != nil {
		t.Fatalf("expanded query did not parse: %v", err)
	}
	if err := ValidateAST(roundTrip); err != nil {
		t.Fatalf("expanded query did not validate: %v", err)
	}
}

func TestExpandSavedSearchesSupportsNegationAndComposition(t *testing.T) {
	ast, err := Parse("-@saved:foo | @saved:bar")
	if err != nil {
		t.Fatal(err)
	}
	queries := map[string]string{"foo": "a b", "bar": "c | d"}
	if err := ExpandSavedSearches(ast, func(name string) (string, error) { return queries[name], nil }); err != nil {
		t.Fatal(err)
	}
	got := Format(ast)
	if got != `-("a" "b") | ("c" | "d")` {
		t.Fatalf("unexpected expansion: %s", got)
	}
}

func TestExpandSavedSearchesExpandsNestedReferences(t *testing.T) {
	ast, err := Parse("@saved:outer")
	if err != nil {
		t.Fatal(err)
	}
	queries := map[string]string{"outer": "x @saved:inner", "inner": "y | z"}
	if err := ExpandSavedSearches(ast, func(name string) (string, error) { return queries[name], nil }); err != nil {
		t.Fatal(err)
	}
	if got := Format(ast); got != `("x" ("y" | "z"))` {
		t.Fatalf("unexpected nested expansion: %s", got)
	}
}

func TestExpandSavedSearchesTreatsEmptySearchAsAllFiles(t *testing.T) {
	ast, err := Parse("@saved:all tag1 | -@saved:all")
	if err != nil {
		t.Fatal(err)
	}
	if err := ExpandSavedSearches(ast, func(name string) (string, error) { return "", nil }); err != nil {
		t.Fatal(err)
	}
	got := Format(ast)
	if !strings.Contains(got, `"@tagged" | -"@tagged"`) {
		t.Fatalf("empty saved search did not expand to all-files expression: %s", got)
	}
	roundTrip, err := Parse(got)
	if err != nil {
		t.Fatalf("expanded empty saved search did not parse: %v", err)
	}
	if err := ValidateAST(roundTrip); err != nil {
		t.Fatalf("expanded empty saved search did not validate: %v", err)
	}
}

func TestExpandSavedSearchesRejectsCycles(t *testing.T) {
	ast, err := Parse("@saved:a")
	if err != nil {
		t.Fatal(err)
	}
	queries := map[string]string{"a": "@saved:b", "b": "@saved:a"}
	err = ExpandSavedSearches(ast, func(name string) (string, error) { return queries[name], nil })
	if err == nil || !strings.Contains(err.Error(), "saved search cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}
}

func TestSavedMetaTagRequiresName(t *testing.T) {
	if _, err := Parse("@saved:"); err == nil {
		t.Fatal("expected @saved: without a name to be invalid")
	}
}

func TestRenameSavedSearch(t *testing.T) {
	for _, test := range []struct{ expression, newName, want string }{
		{"cat or  -@saved:Old", "New", "cat or  -@saved:New"},
		{`("@Saved:old" | dog) & !@saved:OLD`, "Need for Speed", `("@saved:Need for Speed" | dog) & !"@saved:Need for Speed"`},
		{"@saved:Older @saved:Old", "forget-me-not", `@saved:Older "@saved:forget-me-not"`},
		{`"@saved:Older one" old saved:Old`, "New", `"@saved:Older one" old saved:Old`},
		{"@saved:Old", `say "hi"`, `"@saved:say \"hi\""`},
		{"", "New", ""},
	} {
		got := RenameSavedSearch(test.expression, "Old", test.newName)
		if got != test.want {
			t.Errorf("RenameSavedSearch(%q, Old, %q) = %q, want %q", test.expression, test.newName, got, test.want)
		}
		if got != "" {
			if _, err := Parse(got); err != nil {
				t.Errorf("renamed expression %q does not parse: %v", got, err)
			}
		}
	}
}

func TestExpandSavedSearchesInsideASimilarSearch(t *testing.T) {
	expand := func(raw string) (string, error) {
		ast, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		err = ExpandSavedSearches(ast, func(name string) (string, error) {
			return map[string]string{"cars": "car | bus", "loop": "@similar_to_search:@saved:loop"}[name], nil
		})
		return Format(ast), err
	}
	got, err := expand(`"@similar_to_search:@saved:cars red" -x`)
	if err != nil {
		t.Fatal(err)
	}
	ast, err := Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if value := *ast.Or[0].And[0].Factor.Tag; value != `@similar_to_search:("car" | "bus") "red"` {
		t.Fatalf("expanded to %s", value)
	}
	if _, err := expand("@saved:loop"); err == nil {
		t.Fatal("a saved search may not be based on itself")
	}
}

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
		{"@saved:Older @saved:Old", "forget-me-not", `@saved:Older @saved:forget-me-not`},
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

func TestRenameTagInExpression(t *testing.T) {
	for _, test := range []struct {
		expression, oldName, newName string
		oldNamespace, newNamespace   bool
		want                         string
	}{
		{"photo or  -Artist:X", "artist:x", "painter:y", false, false, "photo or  -painter:y"},
		{`("artist:x" | dog) & !artist:x`, "artist:x", "y", false, false, "(y | dog) & !y"},
		// Searches for the whole namespace are about more than this tag.
		{"artist artist:* artist:xy @smart:artist:x", "artist:x", "y", true, false, "artist artist:* artist:xy @smart:artist:x"},
		{`"@smart:a cat" "@saved:cat" cat-like`, "cat", "dog", false, false, `"@smart:a cat" "@saved:cat" cat-like`},
		{"cat cat:", "cat", "animal:cat", false, false, "animal:cat animal:cat"},
		{"cat cat: cat:*", "cat", "dog", true, false, "(cat | dog) dog: cat:*"},
		{"-cat", "cat", "dog", false, true, "-dog:"},
		{"artist:x", "artist:x", "artist", false, true, "artist:"},
		{"cat cat:", "cat", "cat:black", true, true, "cat cat:black"},
		{"cat", "cat", "Cat", false, false, "cat"},
		// Names that need quotes, and operators that look like names.
		{"cat dog", "cat", "forget-me-not", false, false, "forget-me-not dog"},
		{"!cat dog", "cat", "k-on!", false, false, "!k-on! dog"},
		{"cat dog", "cat", "a,b", false, false, `"a,b" dog`},
		{"cat dog", "cat", "or", false, false, `"or" dog`},
		{"cat dog", "cat", "smile(d)", false, false, `"smile(d)" dog`},
		{`a or b "or"`, "or", "gold", false, false, "a or b gold"},
		{"", "cat", "dog", false, false, ""},
		{"cat (", "cat", "dog", false, false, "dog ("},
	} {
		if got := RenameTag(test.expression, test.oldName, test.newName, test.oldNamespace, test.newNamespace); got != test.want {
			t.Errorf("RenameTag(%q, %s, %s) = %q, want %q", test.expression, test.oldName, test.newName, got, test.want)
		}
	}
}

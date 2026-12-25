package query

import (
	"strings"
	"testing"
)

func TestTagsWithPunctuation(t *testing.T) {
	for _, tag := range []string{
		"k-on!", "what?", "really?!", "copyright:k-on!", "a!b", "rating:-1", "emote:!?", "face:-_-", "c++", "c#", "rock'n'roll", "50%", "a+b=c",
		"~wip", "[draft]", "{x}", "me@home", "<3", "^_^", "$5", "forget-me-not", "not!", "or?", "a;b", `\o/`, "end-",
	} {
		if err := ValidateTag(tag); err != nil {
			t.Errorf("%s: %v", tag, err)
			continue
		}
		// Next to everything that could be mistaken for a part of it.
		for _, expression := range []string{tag + " x", "x " + tag, "(" + tag + "|x)", tag + "&x", "x and " + tag + " and x", "-" + tag, "!" + tag, "not " + tag} {
			expr, err := Parse(expression)
			if err != nil {
				t.Errorf("%s: %v", expression, err)
				continue
			}
			var found, excluded bool
			for _, or := range flatten(expr) {
				if or.Factor.Tag != nil && *or.Factor.Tag == tag {
					found, excluded = true, or.Not
				}
			}
			alone := !strings.Contains(expression, "x ") && !strings.Contains(expression, "x)") && !strings.Contains(expression, "&x") && !strings.HasSuffix(expression, " x")
			wantExcluded := alone && (strings.HasPrefix(expression, "-") || strings.HasPrefix(expression, "!") || strings.HasPrefix(expression, "not "))
			if !found || excluded != wantExcluded {
				t.Errorf("%s: found %v, excluded %v", expression, found, excluded)
			}
		}
		if written := writeTag(tag); written != tag {
			t.Errorf("%s needs quotes: %s", tag, written)
		}
	}
	for _, tag := range []string{"!x", "-x", ":x", "a::b", "a:b:", "", "x y", "x*", "@x", "é"} {
		if ValidateTag(tag) == nil {
			t.Errorf("%q is accepted", tag)
		}
	}
	// These need quotes, also when they end in a backslash.
	for _, tag := range []string{"smile(d)", "a|b", "a&b", "a,b", `a"b`, `(x\`} {
		expr, err := Parse(writeTag(tag) + ` "y"`)
		if err != nil || len(expr.Or) != 1 || len(expr.Or[0].And) != 2 || *expr.Or[0].And[0].Factor.Tag != tag {
			t.Errorf("%s: %v", tag, err)
		}
	}
}

func flatten(expr *Expression) []*Term {
	var terms []*Term
	for _, or := range expr.Or {
		for _, term := range or.And {
			if term.Factor.SubExpr != nil {
				terms = append(terms, flatten(term.Factor.SubExpr)...)
			} else {
				terms = append(terms, term)
			}
		}
	}
	return terms
}

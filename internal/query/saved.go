package query

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/alecthomas/participle/v2/lexer"
)

// SavedSearchResolver resolves a saved-search name to its stored query expression.
type SavedSearchResolver func(name string) (string, error)

// ExpandSavedSearches replaces @saved:<name> factors with parsed sub-expressions.
// Expansion happens on the AST so the saved query remains grouped as one factor
// and therefore cannot change the precedence of the surrounding expression.
func ExpandSavedSearches(expr *Expression, resolve SavedSearchResolver) error {
	if resolve == nil {
		return fmt.Errorf("saved search resolver is required")
	}
	return expandSavedSearches(expr, resolve, nil)
}

func expandSavedSearches(expr *Expression, resolve SavedSearchResolver, stack []string) error {
	if expr == nil {
		return nil
	}
	for _, andTerm := range expr.Or {
		if andTerm == nil {
			continue
		}
		for _, term := range andTerm.And {
			if term == nil || term.Factor == nil {
				continue
			}
			factor := term.Factor
			if factor.SubExpr != nil {
				if err := expandSavedSearches(factor.SubExpr, resolve, stack); err != nil {
					return err
				}
				continue
			}
			if factor.Tag == nil || !strings.HasPrefix(strings.ToLower(*factor.Tag), "@saved:") {
				continue
			}
			meta, err := ParseMetaTag(*factor.Tag)
			if err != nil || meta.Definition.Name != MetaTagSaved {
				if err != nil {
					return err
				}
				continue
			}
			name := strings.TrimSpace(meta.Value)
			key := strings.ToLower(name)
			for _, active := range stack {
				if active == key {
					cycle := append(append([]string(nil), stack...), key)
					return fmt.Errorf("saved search cycle: %s", strings.Join(cycle, " -> "))
				}
			}
			stored, err := resolve(name)
			if err != nil {
				return fmt.Errorf("resolve saved search %q: %w", name, err)
			}

			// Empty saved searches are valid and mean "all files". Represent that
			// truth value using existing query syntax so expansion remains safely
			// round-trippable through Format -> Parse without adding a user-visible
			// internal meta-tag. Every file is either tagged or not tagged.
			if strings.TrimSpace(stored) == "" {
				stored = "(@tagged | -@tagged)"
			}
			sub, err := Parse(stored)
			if err != nil {
				return fmt.Errorf("parse saved search %q: %w", name, err)
			}
			if err := expandSavedSearches(sub, resolve, append(stack, key)); err != nil {
				return err
			}
			factor.Tag = nil
			factor.SubExpr = sub
		}
	}
	return nil
}

// Format renders an AST as a canonical, fully grouped query expression. Tags
// are quoted so meta-tag values containing spaces remain round-trippable.
func Format(expr *Expression) string {
	if expr == nil {
		return ""
	}
	orTerms := make([]string, 0, len(expr.Or))
	for _, andTerm := range expr.Or {
		if andTerm == nil {
			continue
		}
		terms := make([]string, 0, len(andTerm.And))
		for _, term := range andTerm.And {
			if term == nil || term.Factor == nil {
				continue
			}
			factor := ""
			switch {
			case term.Factor.SubExpr != nil:
				factor = "(" + Format(term.Factor.SubExpr) + ")"
			case term.Factor.Tag != nil:
				factor = strconv.Quote(*term.Factor.Tag)
			}
			if factor == "" {
				continue
			}
			if term.Not {
				factor = "-" + factor
			}
			terms = append(terms, factor)
		}
		if len(terms) > 0 {
			orTerms = append(orTerms, strings.Join(terms, " "))
		}
	}
	return strings.Join(orTerms, " | ")
}

const savedSearchPrefix = "@saved:"

// RenameSavedSearch makes an expression refer to a saved search by its new
// name. The rest of the text stays as it was written.
func RenameSavedSearch(expression, oldName, newName string) string {
	return replaceTags(expression, func(value, _ string) (string, bool) {
		if len(value) < len(savedSearchPrefix) || !strings.EqualFold(value[:len(savedSearchPrefix)], savedSearchPrefix) ||
			!strings.EqualFold(strings.TrimSpace(value[len(savedSearchPrefix):]), strings.TrimSpace(oldName)) {
			return "", false
		}
		return writeTag(savedSearchPrefix + newName), true
	})
}

// RenameTag makes an expression find the same files after a tag got a new name.
// The rest of the text stays as it was written.
//
// A bare key also matches every tag in the namespace of that name. The last two
// arguments say whether there are such tags for the old and the new name, apart
// from the renamed tag itself.
func RenameTag(expression, oldName, newName string, oldNamespace, newNamespace bool) string {
	if strings.EqualFold(oldName, newName) {
		return expression
	}
	oldTag, newTag := ParseTag(oldName), ParseTag(newName)
	renamed := newName
	if newTag.Value == "" && newNamespace {
		renamed += ":"
	}
	return replaceTags(expression, func(value, text string) (string, bool) {
		switch {
		case oldTag.Value != "":
			return writeTag(renamed), strings.EqualFold(value, oldName)
		case strings.EqualFold(value, oldName+":"):
			if newTag.Value == "" {
				return writeTag(newName + ":"), true
			}
			return writeTag(newName), true
		case !strings.EqualFold(value, oldName), strings.EqualFold(oldTag.Key, newTag.Key):
			// The bare key still matches a tag that moved into its namespace.
			return "", false
		case oldNamespace:
			return "(" + text + " | " + writeTag(renamed) + ")", true
		default:
			return writeTag(renamed), true
		}
	})
}

// replaceTags replaces the tags of an expression for which replace returns true.
// It gets each tag, and how it is written in the expression.
func replaceTags(expression string, replace func(value, text string) (string, bool)) string {
	lex, err := queryLexer.LexString("", expression)
	if err != nil {
		return expression
	}
	tokens, err := lexer.ConsumeAll(lex)
	if err != nil {
		return expression
	}
	symbols := queryLexer.Symbols()
	var out strings.Builder
	end := 0
	for _, token := range tokens {
		value := token.Value
		switch token.Type {
		case symbols["QuotedString"]:
			if value, err = strconv.Unquote(value); err != nil {
				continue
			}
		case symbols["Tag"]:
			// Outside quotes these are operators.
			if slices.Contains([]string{"and", "or", "not"}, strings.ToLower(value)) {
				continue
			}
		default:
			continue
		}
		replacement, ok := replace(value, token.Value)
		if !ok {
			continue
		}
		out.WriteString(expression[end:token.Pos.Offset])
		out.WriteString(replacement)
		end = token.Pos.Offset + len(token.Value)
	}
	return out.String() + expression[end:]
}

// writeTag quotes a tag if it would be read as something else without quotes,
// like one that contains spaces or ends in "not".
func writeTag(tag string) string {
	expr, err := Parse("x " + tag + " x")
	if err == nil && len(expr.Or) == 1 && len(expr.Or[0].And) == 3 {
		if term := expr.Or[0].And[1]; !term.Not && term.Factor.Tag != nil && *term.Factor.Tag == tag {
			return tag
		}
	}
	return strconv.Quote(tag)
}

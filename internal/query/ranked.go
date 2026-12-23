package query

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SplitRanked takes the term that sorts files by what they show out of an
// expression. The rest is nil if the term was all there is. Such a term only
// has a meaning next to others that must all match. Excluding it reverses the
// order.
func SplitRanked(expr *Expression) (term *ParsedMetaTag, reversed bool, rest *Expression, err error) {
	if !hasRanked(expr) {
		return nil, false, expr, nil
	}
	if len(expr.Or) != 1 {
		return nil, false, nil, fmt.Errorf("smart search cannot be part of an OR")
	}
	var others []*Term
	for _, t := range expr.Or[0].And {
		if t == nil || t.Factor == nil || !hasRankedFactor(t.Factor) {
			others = append(others, t)
			continue
		}
		if term != nil {
			return nil, false, nil, fmt.Errorf("only one smart search at a time is possible")
		}
		if t.Factor.SubExpr != nil {
			var inner *Expression
			if term, reversed, inner, err = SplitRanked(t.Factor.SubExpr); err != nil {
				return nil, false, nil, err
			}
			reversed = reversed != t.Not
			if inner != nil {
				if t.Not {
					return nil, false, nil, fmt.Errorf("smart search cannot be part of an excluded group")
				}
				others = append(others, &Term{Factor: &Factor{SubExpr: inner}})
			}
			continue
		}
		parsed, err := ParseMetaTag(*t.Factor.Tag)
		if err != nil {
			return nil, false, nil, err
		}
		term, reversed = &parsed, t.Not
		// @smart:-car is another way to write -@smart:car.
		if text, minus := strings.CutPrefix(strings.TrimSpace(parsed.Value), "-"); minus && parsed.Definition.Name == MetaTagSmart {
			if parsed.Value = strings.TrimSpace(text); parsed.Value == "" {
				return nil, false, nil, fmt.Errorf("smart search needs a description")
			}
			reversed = !reversed
		}
	}
	if len(others) == 0 {
		return term, reversed, nil, nil
	}
	return term, reversed, &Expression{Or: []*AndTerm{{And: others}}}, nil
}

func hasRanked(expr *Expression) bool {
	if expr == nil {
		return false
	}
	for _, or := range expr.Or {
		for _, t := range or.And {
			if t != nil && t.Factor != nil && hasRankedFactor(t.Factor) {
				return true
			}
		}
	}
	return false
}

func hasRankedFactor(f *Factor) bool {
	if f.Tag == nil {
		return hasRanked(f.SubExpr)
	}
	name, _, _ := strings.Cut(strings.ToLower(*f.Tag), ":")
	return strings.HasPrefix(name, "@") && IsRankedMetaTag(name[1:])
}

// IsRankedMetaTag reports whether a meta-tag sorts files by what they show.
func IsRankedMetaTag(name string) bool {
	return name == MetaTagSmart || name == MetaTagSimilarTo || name == MetaTagSimilarToSearch
}

// Locations is an expression that matches exactly these locations.
func Locations(ids []int64) *Expression {
	if ids == nil {
		ids = []int64{}
	}
	list, _ := json.Marshal(ids)
	text := string(list)
	return &Expression{Or: []*AndTerm{{And: []*Term{{Factor: &Factor{Locations: &text}}}}}}
}

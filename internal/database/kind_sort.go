package database

import "strings"

// Kind sorting has huge tie groups (most of a library is usually "photo").
// SQLite seeks a row-value or OR-shaped keyset cursor on its first column
// only, so a cursor deep inside a tie group would scan the whole group. Each
// direction therefore orders by one unique, index-backed text key whose plain
// range comparison seeks exactly:
//
//	asc:  sort_kind, id ASC  -> sort_kind || char(1) || zero-padded id
//	desc: sort_kind DESC, id ASC
//	      -> sort_kind || char(1) || zero-padded (max int64 - id), descending
//
// char(1) sorts below every character a kind contains, so these keys order
// exactly like the (sort_kind, id) tuples, including kinds that prefix others.
// The expressions must stay identical to the indexes in migration 044.
const (
	kindAscKey  = "l.sort_kind || char(1) || printf('%020d', l.id)"
	kindDescKey = "l.sort_kind || char(1) || printf('%020d', 9223372036854775807 - l.id)"
)

func kindKey(order string) string {
	if strings.EqualFold(order, "desc") {
		return kindDescKey
	}
	return kindAscKey
}

func kindSortClause(order string) string {
	if strings.EqualFold(order, "desc") {
		return kindDescKey + " DESC"
	}
	return kindAscKey + " ASC"
}

func reverseKindSortClause(order string) string {
	if strings.EqualFold(order, "desc") {
		return kindDescKey + " ASC"
	}
	return kindAscKey + " DESC"
}

// kindCursorClause selects rows after (or, with reverse, before) the anchor
// location in kind order.
func (s *Store) kindCursorClause(id int64, order string, reverse bool) (string, []interface{}, error) {
	key := kindKey(order)
	var anchor string
	if err := s.QueryRow(`SELECT `+key+` FROM locations l WHERE l.id = ?`, id).Scan(&anchor); err != nil {
		return "", nil, err
	}
	// Ascending keys grow along the listing; descending keys shrink.
	after := strings.EqualFold(order, "desc") == reverse
	comparison := "<"
	if after {
		comparison = ">"
	}
	return "AND " + key + " " + comparison + " ?", []interface{}{anchor}, nil
}

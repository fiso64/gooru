package gooru

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"gooru.local/internal/query"
	"gooru.local/types"
)

// Every file is similar to some degree, so a ranked search has to end somewhere.
const maxRankedFiles = 300

// Ranker returns how well contents fit the value of a meta-tag that ranks files.
// The scores are false for contents it does not know.
type Ranker func(metaTag, value string) (func(hash string) (float32, bool), error)

// SetRanker makes the terms that rank files work, such as @smart. It must be called
// before the client runs queries.
func (c *Client) SetRanker(ranker Ranker) { c.ranker = ranker }

// rankLocations returns the best matches of an expression with a term that
// ranks files, best first, or worst first if the term is excluded. The rest of the expression decides which files count.
func (c *Client) rankLocations(ast *query.Expression) ([]int64, bool, error) {
	term, reversed, rest, err := query.SplitRanked(ast)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrInvalidQuery, err)
	}
	if term == nil {
		return nil, false, nil
	}
	if c.ranker == nil {
		return nil, false, fmt.Errorf("%w: smart search is not available here", ErrInvalidQuery)
	}
	score, err := c.ranker(term.Definition.Name, strings.TrimSpace(term.Value))
	if err != nil {
		return nil, false, err
	}
	var sqlQuery string
	var args []any
	if rest != nil {
		if sqlQuery, args, err = c.buildQueryASTWith(rest, query.BuildAllLocations); err != nil {
			return nil, false, err
		}
	}
	type match struct {
		id    int64
		score float32
	}
	var matches []match
	if err := c.store.ReadLocationContents(sqlQuery, args, func(id int64, hash string) {
		if s, ok := score(hash); ok {
			if reversed {
				s = -s
			}
			matches = append(matches, match{id, s})
		}
	}); err != nil {
		return nil, false, err
	}
	slices.SortFunc(matches, func(a, b match) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.id, a.id))
	})
	ids := make([]int64, min(len(matches), maxRankedFiles))
	for i := range ids {
		ids[i] = matches[i].id
	}
	return ids, true, nil
}

// ContentHashesByQuery returns what the files that match an expression contain,
// each content once. The expression cannot rank files itself.
func (c *Client) ContentHashesByQuery(expression string) ([]string, error) {
	ast, err := parseAndValidateQuery(expression)
	if err != nil {
		return nil, err
	}
	if term, _, _, err := query.SplitRanked(ast); err != nil || term != nil {
		return nil, fmt.Errorf("%w: a smart search cannot be based on another one", ErrInvalidQuery)
	}
	sqlQuery, args, err := c.buildQueryASTWith(ast, query.BuildAllLocations)
	if err != nil {
		return nil, err
	}
	var hashes []string
	seen := map[string]struct{}{}
	err = c.store.ReadLocationContents(sqlQuery, args, func(_ int64, hash string) {
		if _, ok := seen[hash]; !ok {
			seen[hash] = struct{}{}
			hashes = append(hashes, hash)
		}
	})
	return hashes, err
}

func (c *Client) rankLocationsByQuery(expression string) ([]int64, bool, error) {
	if !strings.Contains(expression, "@") {
		return nil, false, nil
	}
	ast, err := parseAndValidateQuery(expression)
	if err != nil {
		return nil, false, err
	}
	return c.rankLocations(ast)
}

func (c *Client) rankedFiles(ids []int64, offset, limit int, err error) ([]types.FileInfo, error) {
	if err != nil {
		return nil, err
	}
	start := min(max(offset, 0), len(ids))
	return c.store.GetFileInfosByLocationIDs(ids[start:min(start+limit, len(ids))])
}

func (c *Client) rankedFilesAround(ids []int64, id int64, count int, err error) (before, after []types.FileInfo, _ error) {
	if err != nil {
		return nil, nil, err
	}
	at := slices.Index(ids, id)
	if at < 0 {
		return nil, nil, sql.ErrNoRows
	}
	// The end leads back to the start, and the nearest file comes first on both
	// sides, as in other listings.
	others := append(slices.Clone(ids[at+1:]), ids[:at]...)
	count = min(count, len(others))
	if after, err = c.store.GetFileInfosByLocationIDs(others[:count]); err != nil {
		return nil, nil, err
	}
	slices.Reverse(others)
	before, err = c.store.GetFileInfosByLocationIDs(others[:count])
	return before, after, err
}

package gooru

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gooru.local/internal/query"
	"gooru.local/types"
)

// ErrInvalidQuery marks query parse and validation errors that callers can
// safely present as client input failures.
var ErrInvalidQuery = errors.New("invalid query")

func parseAndValidateQuery(expression string) (*query.Expression, error) {
	ast, err := query.Parse(expression)
	if err != nil {
		return nil, fmt.Errorf("%w: could not parse query: %v", ErrInvalidQuery, err)
	}
	if err := query.ValidateAST(ast); err != nil {
		return nil, fmt.Errorf("%w: invalid tag in query: %v", ErrInvalidQuery, err)
	}
	return ast, nil
}

// debugQuery prints how a search is run. What is searched for stays out of it
// if the library is encrypted: terminals and service logs are not.
func (c *Client) debugQuery(verbose bool, expression, sqlQuery string, args []interface{}) {
	if !verbose {
		return
	}
	if c.encrypted {
		fmt.Fprintf(os.Stderr, "--- DEBUG ---\nBuilt SQL : %s\nSQL Args  : %d values, not shown because the library is encrypted\n-------------\n", sqlQuery, len(args))
		return
	}
	fmt.Fprintf(os.Stderr, "--- DEBUG ---\nExpression: %s\nBuilt SQL : %s\nSQL Args  : %v\n-------------\n", expression, sqlQuery, args)
}

func (c *Client) simpleUserTagCount(ast *query.Expression) (int, bool, error) {
	if len(ast.Or) != 1 || len(ast.Or[0].And) != 1 {
		return 0, false, nil
	}
	term := ast.Or[0].And[0]
	if term.Not || term.Factor.SubExpr != nil || term.Factor.Tag == nil {
		return 0, false, nil
	}
	tagStr := *term.Factor.Tag
	if strings.HasPrefix(tagStr, "@") {
		return 0, false, nil
	}
	parsedTag := query.ParseTag(tagStr)
	if parsedTag.Key == "ext" || parsedTag.Key == "type" || parsedTag.Value == "*" || (parsedTag.Value == "" && !strings.HasSuffix(tagStr, ":")) {
		return 0, false, nil
	}
	count, err := c.store.GetCountForTag(parsedTag.Key, parsedTag.Value)
	return count, true, err
}

type querySQLBuilder func(*query.Expression, map[string]int) (string, []interface{})

func (c *Client) buildQueryASTWith(ast *query.Expression, builder querySQLBuilder) (string, []interface{}, error) {
	if ids, ranked, err := c.rankLocations(ast); err != nil {
		return "", nil, err
	} else if ranked {
		ast = query.Locations(ids)
	}
	tagCounts, err := c.store.BatchGetQueryTagCounts(query.ExtractTags(ast))
	if err != nil {
		return "", nil, fmt.Errorf("could not fetch tag statistics for query optimization: %w", err)
	}
	kinds, err := c.store.KindFacets()
	if err != nil {
		return "", nil, err
	}
	for _, kind := range kinds {
		tagCounts[query.AllFiles+strings.ToLower(kind.Tag)] = kind.Count
		tagCounts[query.AllFiles] += kind.Count
	}
	sqlQuery, args := builder(ast, tagCounts)
	return sqlQuery, args, nil
}

func (c *Client) buildQueryAST(ast *query.Expression) (string, []interface{}, error) {
	return c.buildQueryASTWith(ast, query.Build)
}

func (c *Client) buildQueryWith(expression string, builder querySQLBuilder) (string, []interface{}, error) {
	if strings.TrimSpace(expression) == "" {
		return "", nil, nil
	}
	ast, err := parseAndValidateQuery(expression)
	if err != nil {
		return "", nil, err
	}
	return c.buildQueryASTWith(ast, builder)
}

// buildQuery parses an expression into a SQL subquery that returns matching content hashes.
func (c *Client) buildQuery(expression string) (string, []interface{}, error) {
	return c.buildQueryWith(expression, query.Build)
}

// buildLocationQuery parses an expression into a SQL subquery that returns
// matching location IDs for browse/search endpoints.
func (c *Client) buildLocationQuery(expression string) (string, []interface{}, error) {
	return c.buildQueryWith(expression, query.BuildLocations)
}

// GetTagsForFile retrieves all tags for a given file, with a safety check and status.
func (c *Client) GetTagsForFile(filePath string, useMetadataHeuristic bool) ([]string, types.FileStatus, error) {
	absPath, err := resolvePath(filePath)
	if err != nil {
		return nil, 0, err
	}

	fsInfo, err := os.Stat(absPath)
	if err != nil {
		// Propagate FS errors like permission denied or file not existing.
		return nil, 0, err
	}

	dbInfo, err := c.store.GetLocationByPath(absPath)
	if err != nil && err != sql.ErrNoRows {
		return nil, 0, fmt.Errorf("database lookup failed: %w", err)
	}
	pathInDb := err != sql.ErrNoRows

	// --- Heuristic Path (Path-Centric) ---
	if useMetadataHeuristic {
		if !pathInDb {
			return []string{}, types.StatusNotInDB, nil
		}
		if fsInfo.Size() != dbInfo.Size || fsInfo.ModTime().Unix() != dbInfo.ModTime {
			return []string{}, types.StatusModified, nil
		}
		tags, err := c.store.GetTagsForContent(dbInfo.Hash)
		return tags, types.StatusOK, err
	}

	// --- Default Path (Content-Centric) ---
	currentHash, err := c.hasher.HashFile(absPath)
	if err != nil {
		return nil, 0, fmt.Errorf("could not hash file for verification: %w", err)
	}

	if pathInDb {
		if currentHash == dbInfo.Hash {
			tags, err := c.store.GetTagsForContent(dbInfo.Hash)
			return tags, types.StatusOK, err
		}
		// Path is known, but content has changed.
		return []string{}, types.StatusModified, nil
	}

	// Path is not in DB. Classify the content independently of whether it has tags.
	return c.getUntrackedContentStatus(currentHash)
}

// CountFilesByQuery counts files matching a query expression.
// It uses fast, pre-calculated counts for simple single-tag queries.
func (c *Client) CountFilesByQuery(expression string, verbose bool) (int, error) {
	trimmedExpr := strings.TrimSpace(expression)
	if trimmedExpr == "" {
		return c.store.CountAllFiles()
	}

	ast, err := parseAndValidateQuery(trimmedExpr)
	if err != nil {
		return 0, err
	}

	if count, ok, err := c.simpleUserTagCount(ast); ok {
		return count, err
	}

	// Fallback to full query for complex expressions using the already parsed AST.
	sqlQuery, args, err := c.buildQueryAST(ast)
	if err != nil {
		return 0, err
	}
	if sqlQuery == "" {
		return 0, nil
	}

	c.debugQuery(verbose, expression, sqlQuery, args)

	return c.store.GetCountByContentQuery(sqlQuery, args)
}

// CountFileLocationsByQuery counts tracked file locations matching a query expression.
func (c *Client) CountFileLocationsByQuery(expression string, verbose bool) (int, error) {
	trimmedExpr := strings.TrimSpace(expression)
	if trimmedExpr == "" {
		return c.store.CountAllFiles()
	}
	sqlQuery, args, err := c.buildLocationQuery(trimmedExpr)
	if err != nil {
		return 0, err
	}
	if sqlQuery == "" {
		return 0, nil
	}
	c.debugQuery(verbose, expression, sqlQuery, args)
	return c.store.GetCountByLocationQuery(sqlQuery, args)
}

// ExistsFilesByQuery checks if any files match a query expression.
// It is optimized to be faster than counting by stopping at the first match.
func (c *Client) ExistsFilesByQuery(expression string, verbose bool) (bool, error) {
	trimmedExpr := strings.TrimSpace(expression)
	if trimmedExpr == "" {
		count, err := c.store.CountAllFiles()
		return count > 0, err
	}

	ast, err := parseAndValidateQuery(trimmedExpr)
	if err != nil {
		return false, err
	}

	if count, ok, err := c.simpleUserTagCount(ast); ok {
		return count > 0, err
	}

	// Fallback to full query for complex expressions using the already parsed AST.
	sqlQuery, args, err := c.buildQueryAST(ast)
	if err != nil {
		return false, err
	}
	if sqlQuery == "" {
		return false, nil
	}

	c.debugQuery(verbose, expression, sqlQuery, args)

	return c.store.ExistsByContentQuery(sqlQuery, args)
}

// GetFileInfoForFile retrieves file info for a given file, with a safety check and status.
func (c *Client) GetFileInfoForFile(filePath string, useMetadataHeuristic bool) (types.FileInfo, types.FileStatus, error) {
	absPath, err := resolvePath(filePath)
	if err != nil {
		return types.FileInfo{Path: filePath}, 0, err
	}

	fsInfo, err := os.Stat(absPath)
	if err != nil {
		// Propagate FS errors. Caller can handle os.IsNotExist if they want.
		return types.FileInfo{Path: filePath}, 0, err
	}

	dbInfo, err := c.store.GetLocationByPath(absPath)
	if err != nil && err != sql.ErrNoRows {
		return types.FileInfo{Path: filePath}, 0, fmt.Errorf("database lookup failed: %w", err)
	}
	pathInDb := err != sql.ErrNoRows

	// --- Heuristic Path (Path-Centric) ---
	if useMetadataHeuristic {
		if !pathInDb {
			return types.FileInfo{Path: filePath, Size: fsInfo.Size()}, types.StatusNotInDB, nil
		}
		if fsInfo.Size() != dbInfo.Size || fsInfo.ModTime().Unix() != dbInfo.ModTime {
			return types.FileInfo{Path: filePath, Size: fsInfo.Size()}, types.StatusModified, nil
		}
		tags, err := c.store.GetTagsForContent(dbInfo.Hash)
		if err != nil {
			return types.FileInfo{Path: filePath}, 0, err
		}
		return types.FileInfo{Path: filePath, Hash: dbInfo.Hash, Size: dbInfo.Size, ModTime: dbInfo.ModTime, Tags: tags}, types.StatusOK, nil
	}

	// --- Default Path (Content-Centric) ---
	currentHash, err := c.hasher.HashFile(absPath)
	if err != nil {
		return types.FileInfo{Path: filePath}, 0, fmt.Errorf("could not hash file for verification: %w", err)
	}

	if pathInDb {
		if currentHash == dbInfo.Hash {
			tags, err := c.store.GetTagsForContent(dbInfo.Hash)
			if err != nil {
				return types.FileInfo{Path: filePath}, 0, err
			}
			return types.FileInfo{Path: filePath, Hash: dbInfo.Hash, Size: dbInfo.Size, ModTime: dbInfo.ModTime, Tags: tags}, types.StatusOK, nil
		}
		// Path is known, but content has changed.
		return types.FileInfo{Path: filePath, Size: fsInfo.Size()}, types.StatusModified, nil
	}

	tags, status, err := c.getUntrackedContentStatus(currentHash)
	if err != nil {
		return types.FileInfo{Path: filePath}, 0, err
	}
	fileInfo := types.FileInfo{
		Path:    filePath,
		Hash:    currentHash,
		Size:    fsInfo.Size(),
		ModTime: fsInfo.ModTime().Unix(),
		Tags:    tags,
	}
	return fileInfo, status, nil
}

// GetFileInfoForSource computes content identity and status from a supplied
// plaintext random-access source while treating filePath as the logical storage
// location. It mirrors the content-centric branch of GetFileInfoForFile without
// requiring the logical path itself to contain plaintext bytes.
func (c *Client) GetFileInfoForSource(filePath string, source io.ReaderAt, size int64, modTime int64) (types.FileInfo, types.FileStatus, error) {
	absPath, err := resolvePath(filePath)
	if err != nil {
		return types.FileInfo{Path: filePath}, 0, err
	}
	currentHash, err := c.hasher.HashSource(source, size)
	if err != nil {
		return types.FileInfo{Path: filePath}, 0, fmt.Errorf("could not hash file source for verification: %w", err)
	}
	dbInfo, err := c.store.GetLocationByPath(absPath)
	if err != nil && err != sql.ErrNoRows {
		return types.FileInfo{Path: filePath}, 0, fmt.Errorf("database lookup failed: %w", err)
	}
	pathInDB := err != sql.ErrNoRows
	if pathInDB {
		if currentHash != dbInfo.Hash {
			return types.FileInfo{Path: filePath, Hash: currentHash, Size: size, ModTime: modTime}, types.StatusModified, nil
		}
		tags, err := c.store.GetTagsForContent(dbInfo.Hash)
		if err != nil {
			return types.FileInfo{Path: filePath}, 0, err
		}
		return types.FileInfo{Path: filePath, Hash: dbInfo.Hash, Size: size, ModTime: modTime, Tags: tags}, types.StatusOK, nil
	}
	tags, status, err := c.getUntrackedContentStatus(currentHash)
	if err != nil {
		return types.FileInfo{Path: filePath}, 0, err
	}
	info := types.FileInfo{Path: filePath, Hash: currentHash, Size: size, ModTime: modTime, Tags: tags}
	return info, status, nil
}

// ContentExists reports whether a content hash is already tracked.
func (c *Client) ContentExists(hash string) (bool, error) {
	return c.store.ContentExists(hash)
}

// ListAllFiles lists all files known to the system.
func (c *Client) ListAllFiles() ([]string, error) {
	return c.store.ListAllFiles()
}

// ListFilesByTag lists all files associated with a given tag.
func (c *Client) ListFilesByTag(tag string) ([]string, error) {
	if err := query.ValidateTag(tag); err != nil {
		return nil, err
	}
	parsedTag := query.ParseTag(tag)
	return c.store.ListFilesByTag(parsedTag.Key, parsedTag.Value)
}

// ListFilesByTagsAnd lists all files associated with a given set of tags (AND query),
// while excluding any files that have any of the specified notTags.
func (c *Client) ListFilesByTagsAnd(tags []string, notTags []string) ([]string, error) {
	if err := query.ValidateTags(tags); err != nil {
		return nil, err
	}
	// Note: We use ValidateTags here, which disallows query-specific characters like '*'.
	// This is correct as this helper method is for simple, direct tag matching.
	if err := query.ValidateTags(notTags); err != nil {
		return nil, err
	}
	parsedTags := query.ParseTags(tags)
	parsedNotTags := query.ParseTags(notTags)
	return c.store.ListFilesByTagsAnd(parsedTags, parsedNotTags)
}

// ListFilesByQuery parses and executes a complex query expression.
func (c *Client) ListFilesByQuery(expression string, verbose bool) ([]string, error) {
	sqlQuery, args, err := c.buildQuery(expression)
	if err != nil {
		return nil, err
	}
	if sqlQuery == "" {
		return []string{}, nil
	}

	c.debugQuery(verbose, expression, sqlQuery, args)

	return c.store.GetPathsByContentQuery(sqlQuery, args)
}

// GetAllFilesInfo gets detailed info for all files known to the system.
func (c *Client) GetAllFilesInfo() ([]types.FileInfo, error) {
	return c.store.GetAllFilesInfo()
}

// GetAllFilesInfoPage gets one bounded page of files known to the system.
func (c *Client) GetAllFilesInfoPage(limit int, offset int) ([]types.FileInfo, error) {
	return c.store.GetAllFilesInfoPage(limit, offset)
}

// GetFileInfoByLocationID gets detailed info for a tracked file by its stable location ID.
func (c *Client) GetFileInfoByLocationID(id int64) (types.FileInfo, error) {
	return c.store.GetFileInfoByLocationID(id)
}

// GetFilesInfoByTag gets detailed info for all files associated with a given tag.
func (c *Client) GetFilesInfoByTag(tag string) ([]types.FileInfo, error) {
	if err := query.ValidateTag(tag); err != nil {
		return nil, err
	}
	parsedTag := query.ParseTag(tag)
	return c.store.GetFilesInfoByTag(parsedTag.Key, parsedTag.Value)
}

// GetFilesInfoByTagsAnd gets detailed info for all files associated with a given set of tags (AND query),
// while excluding any files that have any of the specified notTags.
func (c *Client) GetFilesInfoByTagsAnd(tags []string, notTags []string) ([]types.FileInfo, error) {
	if err := query.ValidateTags(tags); err != nil {
		return nil, err
	}
	if err := query.ValidateTags(notTags); err != nil {
		return nil, err
	}
	parsedTags := query.ParseTags(tags)
	parsedNotTags := query.ParseTags(notTags)
	return c.store.GetFilesInfoByTagsAnd(parsedTags, parsedNotTags)
}

// GetFilesInfoByQuery parses and executes a complex query expression, returning full file info.
func (c *Client) GetFilesInfoByQuery(expression string, verbose bool) ([]types.FileInfo, error) {
	sqlQuery, args, err := c.buildQuery(expression)
	if err != nil {
		return nil, err
	}
	if sqlQuery == "" {
		return []types.FileInfo{}, nil
	}

	c.debugQuery(verbose, expression, sqlQuery, args)

	return c.store.GetFilesInfoByContentQuery(sqlQuery, args)
}

// ListPublicFileIDsByQuery returns only stable public IDs for matching tracked locations.
// It deliberately avoids materializing FileInfo rows for large immutable selections.
func (c *Client) ListPublicFileIDsByQuery(expression string, verbose bool) ([]string, error) {
	sqlQuery, args, err := c.buildLocationQuery(expression)
	if err != nil {
		return nil, err
	}
	if sqlQuery == "" {
		return c.store.ListAllPublicFileIDs()
	}
	c.debugQuery(verbose, expression, sqlQuery, args)
	return c.store.GetPublicFileIDsByLocationQuery(sqlQuery, args)
}

// GetFilesInfoByQuerySorted parses and executes a location query, returning all matching files in the requested order.
func (c *Client) GetFilesInfoByQuerySorted(expression string, sort string, order string, verbose bool) ([]types.FileInfo, error) {
	if ids, ranked, err := c.rankLocationsByQuery(expression); ranked || err != nil {
		return c.rankedFiles(ids, 0, len(ids), err)
	}
	sqlQuery, args, err := c.buildLocationQuery(expression)
	if err != nil {
		return nil, err
	}
	if sqlQuery == "" {
		return c.store.GetAllFilesInfoSorted(sort, order)
	}
	c.debugQuery(verbose, expression, sqlQuery, args)
	return c.store.GetFilesInfoByLocationQuerySorted(sqlQuery, args, sort, order)
}

// GetFilesInfoByQueryPage parses and executes a query expression with bounded pagination.
func (c *Client) GetFilesInfoByQueryPage(expression string, limit int, offset int, verbose bool) ([]types.FileInfo, error) {
	sqlQuery, args, err := c.buildQuery(expression)
	if err != nil {
		return nil, err
	}
	if sqlQuery == "" {
		return []types.FileInfo{}, nil
	}

	c.debugQuery(verbose, expression, sqlQuery, args)

	return c.store.GetFilesInfoByContentQueryPage(sqlQuery, args, limit, offset)
}

func (c *Client) GetFilesInfoByQueryPageSorted(expression string, limit int, cursor *types.PageCursor, sort string, order string, verbose bool) ([]types.FileInfo, error) {
	if ids, ranked, err := c.rankLocationsByQuery(expression); ranked || err != nil {
		offset := 0
		if cursor != nil {
			offset = cursor.Offset
		}
		return c.rankedFiles(ids, offset, limit, err)
	}
	sqlQuery, args, err := c.buildLocationQuery(expression)
	if err != nil {
		return nil, err
	}
	if sqlQuery == "" {
		return c.store.GetAllFilesInfoPageSorted(limit, cursor, sort, order)
	}
	c.debugQuery(verbose, expression, sqlQuery, args)
	return c.store.GetFilesInfoByLocationQueryPageSorted(sqlQuery, args, limit, cursor, sort, order)
}

func (c *Client) GetFilesInfoByQueryPageSortedOffset(expression string, limit int, offset int, sort string, order string, verbose bool) ([]types.FileInfo, error) {
	if ids, ranked, err := c.rankLocationsByQuery(expression); ranked || err != nil {
		return c.rankedFiles(ids, offset, limit, err)
	}
	sqlQuery, args, err := c.buildLocationQuery(expression)
	if err != nil {
		return nil, err
	}
	if sqlQuery == "" {
		return c.store.GetAllFilesInfoPageSortedOffset(limit, offset, sort, order)
	}
	c.debugQuery(verbose, expression, sqlQuery, args)
	return c.store.GetFilesInfoByLocationQueryPageSortedOffset(sqlQuery, args, limit, offset, sort, order)
}

func (c *Client) KindFacets() ([]types.TagWithCount, error) {
	return c.store.KindFacets()
}

func (c *Client) KindFacetsByQuery(expression string, verbose bool) ([]types.TagWithCount, error) {
	if kind, ok := simpleKindFacetFilter(expression); ok {
		facets, err := c.store.KindFacets()
		if err != nil {
			return nil, err
		}
		return filterKindFacet(facets, kind), nil
	}
	if filter, ok := parseSimpleUserTagFacetFilter(expression); ok {
		if filter.KeyOnly {
			return c.store.KindFacetsForTagKey(filter.Tag.Key)
		}
		return c.store.KindFacetsForTag(filter.Tag.Key, filter.Tag.Value)
	}
	if exclusions, ok := parseSimpleUserTagFacetExclusions(expression); ok {
		return c.kindFacetsForUserTagExclusions(exclusions)
	}
	sqlQuery, args, err := c.buildQueryWith(expression, query.BuildAllLocations)
	if err != nil {
		return nil, err
	}
	if sqlQuery == "" {
		return c.store.KindFacets()
	}
	c.debugQuery(verbose, expression, sqlQuery, args)
	return c.store.KindFacetsByLocationQuery(sqlQuery, args)
}

func (c *Client) TagSuggestions(prefix string, limit int, unlisted ...string) ([]types.TagWithCount, error) {
	return c.store.ListTagSuggestions(prefix, limit, unlisted...)
}

func (c *Client) NamespaceSuggestions(prefix string, limit int) ([]types.TagWithCount, error) {
	return c.store.ListNamespaceSuggestions(prefix, limit)
}

func (c *Client) TagValueSuggestions(namespace string, valuePrefix string, limit int) ([]types.TagWithCount, error) {
	return c.store.ListTagValueSuggestions(namespace, valuePrefix, limit)
}

func (c *Client) TagNamespaces() ([]string, error) {
	return c.store.ListTagNamespaces()
}

func (c *Client) DeleteLocationByID(id int64) (bool, error) {
	return c.store.DeleteLocationByID(id)
}

func (c *Client) GetFileInfoByPath(path string) (types.FileInfo, error) {
	return c.store.GetFileInfoByPath(path)
}

func (c *Client) GetMediaMetadata(locationID int64) (types.MediaMetadata, error) {
	return c.store.GetMediaMetadata(locationID)
}

func (c *Client) UpsertMediaMetadata(meta types.MediaMetadata) error {
	return c.store.UpsertMediaMetadata(meta)
}

func (c *Client) ListSavedSearches(userID string) ([]types.SavedSearch, error) {
	return c.store.ListSavedSearches(userID)
}

func (c *Client) CreateSavedSearch(item types.SavedSearch) (types.SavedSearch, error) {
	return c.store.CreateSavedSearch(item)
}

func (c *Client) UpdateSavedSearch(item types.SavedSearch) (types.SavedSearch, error) {
	return c.store.UpdateSavedSearch(item, query.RenameSavedSearch)
}

func (c *Client) DeleteSavedSearch(userID string, id string) (bool, error) {
	return c.store.DeleteSavedSearch(userID, id)
}

// GetAllTags retrieves all tags from the database.
func (c *Client) GetAllTags() ([]string, error) {
	return c.GetTags(0)
}

// GetTags retrieves tags from the database, optionally bounded by limit. Tags
// of the unlisted namespaces are left out, except for the plain key.
func (c *Client) GetTags(limit int, unlisted ...string) ([]string, error) {
	return c.store.GetTags(limit, unlisted...)
}

// GetAllTagsWithCounts retrieves all tags and their usage counts, sorted by count descending.
func (c *Client) GetAllTagsWithCounts() ([]types.TagWithCount, error) {
	return c.GetTagsWithCounts(0)
}

// GetTagsWithCounts retrieves tags and counts, optionally bounded by limit.
// Tags of the unlisted namespaces are left out, except for the plain key.
func (c *Client) GetTagsWithCounts(limit int, unlisted ...string) ([]types.TagWithCount, error) {
	return c.store.GetTagsWithCounts(limit, unlisted...)
}

// CountTags returns the total number of tags GetTags (or GetTagsWithCounts,
// when counts is true) would return without a limit.
func (c *Client) CountTags(counts bool, unlisted ...string) (int, error) {
	if counts {
		return c.store.CountTagsWithCounts(unlisted...)
	}
	return c.store.CountTags(unlisted...)
}

// CountTagsInNamespaces returns how many tags each of the namespaces has.
func (c *Client) CountTagsInNamespaces(namespaces []string) ([]types.TagWithCount, error) {
	return c.store.CountTagsOfKeys(namespaces)
}

// GetFilesInfoByQueryAround resolves both sides of a file within the complete
// query, sharing the same location-query compiler and ordering as grid paging.
func (c *Client) GetFilesInfoByQueryAround(expression string, id int64, sort, order string, count int, verbose bool) ([]types.FileInfo, []types.FileInfo, error) {
	if ids, ranked, err := c.rankLocationsByQuery(expression); ranked || err != nil {
		return c.rankedFilesAround(ids, id, count, err)
	}
	sqlQuery, args, err := c.buildLocationQuery(expression)
	if err != nil {
		return nil, nil, err
	}
	c.debugQuery(verbose, expression, sqlQuery, args)
	return c.store.GetFilesInfoByLocationQueryAround(sqlQuery, args, id, sort, order, count)
}

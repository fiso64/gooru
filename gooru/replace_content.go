package gooru

import (
	"io"

	"gooru.local/types"
)

// HashContent computes the library's content identity of an open source.
func (c *Client) HashContent(source io.ReaderAt, size int64) (string, error) {
	return c.hasher.HashSource(source, size)
}

// ReplaceLocationContent points the location at path to new content, and to a
// new path or storage path if next has one. The location keeps its public ID
// and its tags. It fails if the location no longer has the old content.
func (c *Client) ReplaceLocationContent(oldHash, path string, next types.LocationInfo) error {
	return c.store.ReplaceLocationContent(oldHash, path, next)
}

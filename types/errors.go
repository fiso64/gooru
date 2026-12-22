package types

import "errors"

// Reasons a tag cannot be renamed.
var (
	ErrInvalidTag  = errors.New("invalid tag name")
	ErrTagExists   = errors.New("already exists")
	ErrTagNotFound = errors.New("not found")
)

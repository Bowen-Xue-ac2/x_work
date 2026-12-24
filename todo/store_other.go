//go:build !windows

package todo

import "bytes"

// The portable build relies on a 0700 user cache directory and 0600 files.
func protect(raw []byte, _ bool) ([]byte, error) { return bytes.Clone(raw), nil }

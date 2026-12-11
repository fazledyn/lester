//go:build !windows

package fsutil

// LongPath is the identity outside Windows.
func LongPath(p string) string { return p }

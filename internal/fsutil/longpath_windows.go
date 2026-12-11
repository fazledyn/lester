package fsutil

import (
	"path/filepath"
	"strings"
)

// LongPath returns p in the \\?\ form Win32 APIs need for paths longer than
// MAX_PATH. The os package does this itself; this is for direct API calls.
func LongPath(p string) string {
	if len(p) < 248 || strings.HasPrefix(p, `\\?\`) || !filepath.IsAbs(p) {
		return p
	}
	if strings.HasPrefix(p, `\\`) { // UNC: \\server\share -> \\?\UNC\server\share
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}

package fsutil

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isInUse reports errors meaning another program has the file open,
// which is normal for %TEMP% and Explorer's thumbnail cache.
func isInUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

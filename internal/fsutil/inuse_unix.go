//go:build unix

package fsutil

import (
	"errors"
	"syscall"
)

// isInUse reports errors meaning another program holds the file.
func isInUse(err error) bool {
	return errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.ETXTBSY)
}

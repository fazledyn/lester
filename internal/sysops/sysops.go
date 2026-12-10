// Package sysops wraps OS facilities that are not plain file operations:
// the Windows Recycle Bin and Windows services.
package sysops

import "errors"

// ErrUnsupported is returned on platforms without the facility.
var ErrUnsupported = errors.New("not supported on this platform")

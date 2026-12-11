// Package termcap prepares the terminal for Lester's plain-text output.
package termcap

import "os"

// EnableVT makes escape sequences (colours, clearing the progress line)
// work on f and reports whether they do. On Windows this switches the
// console into virtual-terminal mode; Unix terminals always support it.
func EnableVT(f *os.File) bool { return enableVT(f) }

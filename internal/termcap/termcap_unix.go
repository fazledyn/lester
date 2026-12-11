//go:build !windows

package termcap

import "os"

func enableVT(*os.File) bool { return true }

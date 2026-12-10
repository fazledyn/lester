//go:build unix

package fsutil

import (
	"io/fs"
	"syscall"
)

func sysStat(fi fs.FileInfo) statInfo {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return statInfo{onDisk: fi.Size(), nlink: 1}
	}
	return statInfo{
		id:     fileID{dev: uint64(st.Dev), ino: uint64(st.Ino)},
		hasID:  true,
		nlink:  uint64(st.Nlink),
		onDisk: int64(st.Blocks) * 512,
	}
}

func device(fi fs.FileInfo) (uint64, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true
}

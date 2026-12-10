package fsutil

import "io/fs"

// On Windows we use logical size; volume crossing only happens through
// reparse points (mounted folders, junctions), which are never followed.
func sysStat(fi fs.FileInfo) statInfo {
	return statInfo{onDisk: fi.Size(), nlink: 1}
}

func device(fs.FileInfo) (uint64, bool) { return 0, false }

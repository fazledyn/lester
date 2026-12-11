package analyzer

import (
	"io/fs"

	"github.com/fazledyn/lester/internal/fsutil"
)

type fileID struct{ dev, ino uint64 }

type statInfo struct {
	id     fileID
	hasID  bool
	nlink  uint64
	onDisk int64
}

func sysStat(fi fs.FileInfo) statInfo {
	s := fsutil.Stat(fi)
	return statInfo{id: fileID{s.Dev, s.Ino}, hasID: s.HasID, nlink: s.Nlink, onDisk: s.OnDisk}
}

func device(fi fs.FileInfo) (uint64, bool) { return fsutil.Device(fi) }

func isLink(m fs.FileMode) bool { return fsutil.IsLink(m) }

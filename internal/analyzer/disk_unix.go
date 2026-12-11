//go:build unix

package analyzer

import "golang.org/x/sys/unix"

// DiskUsage returns the total and available bytes of the file system
// holding path.
func DiskUsage(path string) (total, free int64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bs := int64(st.Bsize)
	return int64(st.Blocks) * bs, int64(st.Bavail) * bs, nil
}

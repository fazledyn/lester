package analyzer

import "golang.org/x/sys/windows"

// DiskUsage returns the total and available bytes of the volume holding path.
func DiskUsage(path string) (total, free int64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var avail, tot, totFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &tot, &totFree); err != nil {
		return 0, 0, err
	}
	return int64(tot), int64(avail), nil
}

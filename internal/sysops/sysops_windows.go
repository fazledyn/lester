package sysops

import (
	"context"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

var (
	shell32               = windows.NewLazySystemDLL("shell32.dll")
	procSHQueryRecycleBin = shell32.NewProc("SHQueryRecycleBinW")
	procSHEmptyRecycleBin = shell32.NewProc("SHEmptyRecycleBinW")
)

// shQueryRBInfo mirrors SHQUERYRBINFO (naturally aligned on 64-bit).
type shQueryRBInfo struct {
	cbSize      uint32
	i64Size     int64
	i64NumItems int64
}

const (
	sherbNoConfirmation = 0x1
	sherbNoProgressUI   = 0x2
	sherbNoSound        = 0x4
)

// RecycleBinSize returns the bytes in the Recycle Bin across all drives.
func RecycleBinSize() (int64, error) {
	info := shQueryRBInfo{cbSize: uint32(unsafe.Sizeof(shQueryRBInfo{}))}
	hr, _, _ := procSHQueryRecycleBin.Call(0, uintptr(unsafe.Pointer(&info)))
	if hr != 0 {
		return 0, fmt.Errorf("SHQueryRecycleBin: HRESULT 0x%08x", uint32(hr))
	}
	return info.i64Size, nil
}

// EmptyRecycleBin empties the Recycle Bin on all drives without UI.
func EmptyRecycleBin() error {
	hr, _, _ := procSHEmptyRecycleBin.Call(0, 0, sherbNoConfirmation|sherbNoProgressUI|sherbNoSound)
	// E_UNEXPECTED is returned when the bin is already empty.
	if hr != 0 && uint32(hr) != 0x8000FFFF {
		return fmt.Errorf("SHEmptyRecycleBin: HRESULT 0x%08x", uint32(hr))
	}
	return nil
}

// StopService stops a service and waits for it. It reports whether the
// service was running (and so should be started again afterwards).
func StopService(ctx context.Context, name string) (bool, error) {
	m, err := mgr.Connect()
	if err != nil {
		return false, err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return false, err
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return false, err
	}
	if st.State == svc.Stopped {
		return false, nil
	}
	if _, err := s.Control(svc.Stop); err != nil {
		return false, fmt.Errorf("stop %s: %w", name, err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for st.State != svc.Stopped {
		if time.Now().After(deadline) {
			return true, fmt.Errorf("timed out stopping %s", name)
		}
		select {
		case <-ctx.Done():
			return true, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		if st, err = s.Query(); err != nil {
			return true, err
		}
	}
	return true, nil
}

// StartService starts a service.
func StartService(name string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.Start()
}

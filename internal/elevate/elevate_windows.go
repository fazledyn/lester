package elevate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// shellExecuteInfo mirrors SHELLEXECUTEINFOW (natural alignment on 64-bit).
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     windows.Handle
}

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	seeMaskFlagNoUI       = 0x00000400
	swHide                = 0
)

// TerminalCmd is nil on Windows: the UAC prompt is a separate window, so
// callers use Launch without suspending the terminal UI.
func TerminalCmd(string, Files, int) *exec.Cmd { return nil }

// ErrDeclined is returned when the user says no at the UAC prompt.
var ErrDeclined = errors.New("administrator access was declined")

// Launch starts an elevated `lester.exe __exec-plan ...` through UAC and
// waits for it. The helper has no console; it reports via the result file.
func Launch(ctx context.Context, exe string, f Files, interactive bool) error {
	if !interactive {
		return errors.New("administrator rights need an interactive UAC prompt; run in a terminal")
	}
	params := strings.Join([]string{
		HiddenCommand, "--plan", syscall.EscapeArg(f.Plan), "--result", syscall.EscapeArg(f.Result),
	}, " ")
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	par, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return err
	}
	info := shellExecuteInfo{
		fMask:        seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: par,
		nShow:        swHide,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return ErrDeclined
		}
		return fmt.Errorf("ShellExecuteEx: %w", callErr)
	}
	if info.hProcess == 0 {
		return errors.New("elevated helper did not start")
	}
	defer windows.CloseHandle(info.hProcess)

	done := make(chan error, 1)
	go func() {
		_, err := windows.WaitForSingleObject(info.hProcess, windows.INFINITE)
		done <- err
	}()
	select {
	case <-ctx.Done():
		_ = windows.TerminateProcess(info.hProcess, 1)
		return ctx.Err()
	case err := <-done:
		if err != nil {
			return err
		}
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.hProcess, &code); err == nil && code != 0 && code != 3 {
		return fmt.Errorf("elevated helper exited with code %d", code)
	}
	return nil
}

// checkOwner: on Windows the plan lives in the user's own LOCALAPPDATA,
// which other standard users cannot write to; ownership is not re-checked.
func checkOwner(string, fs.FileInfo) error { return nil }

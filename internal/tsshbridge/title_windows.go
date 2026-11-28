//go:build windows

package tsshbridge

import (
	"syscall"
	"unsafe"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleTitleW = kernel32.NewProc("SetConsoleTitleW")
)

// setTitle sets the console window title through the Win32 API, which works
// before tssh switches the console into virtual-terminal mode.
func setTitle(title string) {
	if title == "" {
		return
	}
	ptr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	_, _, _ = procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(ptr)))
}

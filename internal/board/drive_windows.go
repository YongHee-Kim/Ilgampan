package board

import (
	"syscall"
	"unsafe"
)

var getDriveType = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")

// isRemoteDrive reports whether a drive such as `Z:\` is a mapped network drive.
func isRemoteDrive(root string) bool {
	const driveRemote = 4
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	t, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(p)))
	return t == driveRemote
}

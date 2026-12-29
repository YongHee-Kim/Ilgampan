package board

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var errLocked = errors.New("locked by another program")

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

// lockFile creates the file if needed and locks it until it is closed. Windows
// also releases the lock when the program ends in any way, so an old file is
// harmless. If someone else has the lock, it returns errLocked without waiting.
func lockFile(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// Without FILE_SHARE_DELETE, the file can't be deleted while it is locked.
	// Otherwise a second program could create and lock a new one.
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	const (
		failImmediately    = 1
		exclusive          = 2
		errorLockViolation = syscall.Errno(33)
	)
	ok, _, err := lockFileEx.Call(uintptr(h), exclusive|failImmediately, 0, 1, 0,
		uintptr(unsafe.Pointer(new(syscall.Overlapped))))
	if ok == 0 {
		syscall.CloseHandle(h)
		if err == errorLockViolation {
			return nil, errLocked
		}
		return nil, &os.PathError{Op: "lock", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

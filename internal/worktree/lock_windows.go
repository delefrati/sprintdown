package worktree

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

const (
	lockExclusive   = 0x2
	lockFailAtOnce  = 0x1
	errLockViolated = syscall.Errno(33)
	errIOPending    = syscall.Errno(997)
)

// lockFile takes an exclusive lock on f without waiting. held says another
// handle has it. The system lets go of it when the handle closes, or the process
// ends in any way. It locks one byte far past the end of the file, since a locked
// byte can't be read by others, and they read the port.
func lockFile(f *os.File) (held bool, err error) {
	overlapped := syscall.Overlapped{OffsetHigh: 0x7fffffff}
	r, _, callErr := lockFileEx.Call(f.Fd(), lockExclusive|lockFailAtOnce, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if r != 0 {
		return false, nil
	}
	if errors.Is(callErr, errLockViolated) || errors.Is(callErr, errIOPending) {
		return true, nil
	}
	return false, callErr
}

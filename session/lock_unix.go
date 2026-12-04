//go:build !windows

package session

import (
	"fmt"
	"os"
	"syscall"
)

// lockSessionFile takes an exclusive advisory lock for one session file and
// returns the release. The lock is on a sibling file so the atomic replace of
// the session itself cannot invalidate it; the kernel releases it when the
// process exits, so a crash cannot leave a session permanently locked.
func lockSessionFile(path string) (func(), error) {
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open session lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, fmt.Errorf("lock session: %w", err)
	}
	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}

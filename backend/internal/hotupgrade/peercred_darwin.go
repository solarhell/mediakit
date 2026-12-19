//go:build darwin

package hotupgrade

import (
	"errors"
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// verifyPeerUID verifies via macOS LOCAL_PEERCRED that the peer process shares the same UID.
func verifyPeerUID(conn *net.UnixConn, expectedUID int) error {
	rawConn, err := conn.SyscallConn()
	if err != nil {
		return fmt.Errorf("hotupgrade: syscall conn: %w", err)
	}
	var (
		xucred  *unix.Xucred
		sockErr error
	)
	if ctrlErr := rawConn.Control(func(fd uintptr) {
		xucred, sockErr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	}); ctrlErr != nil {
		return fmt.Errorf("hotupgrade: read peer cred: %w", ctrlErr)
	}
	if sockErr != nil {
		return fmt.Errorf("hotupgrade: LOCAL_PEERCRED failed: %w", sockErr)
	}
	if xucred == nil {
		return errors.New("hotupgrade: LOCAL_PEERCRED returned nil")
	}
	if int(xucred.Uid) != expectedUID {
		return fmt.Errorf("hotupgrade: peer uid mismatch got=%d want=%d", xucred.Uid, expectedUID)
	}
	return nil
}

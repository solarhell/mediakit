//go:build linux

package hotupgrade

import (
	"errors"
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// verifyPeerUID verifies via Linux SO_PEERCRED that the peer process shares the same UID.
func verifyPeerUID(conn *net.UnixConn, expectedUID int) error {
	rawConn, err := conn.SyscallConn()
	if err != nil {
		return fmt.Errorf("hotupgrade: syscall conn: %w", err)
	}
	var (
		ucred   *unix.Ucred
		sockErr error
	)
	if ctrlErr := rawConn.Control(func(fd uintptr) {
		ucred, sockErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); ctrlErr != nil {
		return fmt.Errorf("hotupgrade: read peer cred: %w", ctrlErr)
	}
	if sockErr != nil {
		return fmt.Errorf("hotupgrade: SO_PEERCRED failed: %w", sockErr)
	}
	if ucred == nil {
		return errors.New("hotupgrade: SO_PEERCRED returned nil")
	}
	if int(ucred.Uid) != expectedUID {
		return fmt.Errorf("hotupgrade: peer uid mismatch got=%d want=%d", ucred.Uid, expectedUID)
	}
	return nil
}

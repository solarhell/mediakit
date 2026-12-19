// Package hotupgrade implements zero-downtime TCP listener handover over a
// Unix domain socket using SCM_RIGHTS, paired with systemd @a/@b dual-slot units.
//
// The successor instance initializes fully, dials upgrade.sock to request the
// active TCP listen file descriptors (verified via SO_PEERCRED / LOCAL_PEERCRED
// same-UID check and listener address match), starts serving HTTP on the
// inherited listeners, publishes its own upgrade.sock atomically, and only then
// sends an explicit ACK triggering the predecessor to stop accepting and drain.
// Any failure before ACK leaves the predecessor untouched with zero downtime.
package hotupgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// ModeCold means no live predecessor was found and listeners were bound fresh.
	ModeCold Mode = "cold"
	// ModeTakeover means listeners were inherited from a live predecessor via SCM_RIGHTS.
	ModeTakeover Mode = "takeover"

	opTakeover = "takeover"
	opAck      = "ack"

	handoverIOTimeout = 10 * time.Second
	maxControlPayload = 8192
	fdByteSize        = 4
)

var errColdStart = errors.New("hotupgrade: cold start")

// Mode identifies how TCP listeners were acquired on startup.
type Mode string

// ListenerSpec declares a named TCP listener participating in handover.
type ListenerSpec struct {
	Name string
	Addr string
}

// Acquired holds listeners before Complete() publishes the new upgrade.sock and sends ACK.
type Acquired struct {
	Listeners    map[string]net.Listener
	Mode         Mode
	sockPath     string
	specs        []ListenerSpec
	tcpListeners map[string]*net.TCPListener
	takeoverConn *net.UnixConn
	done         bool
}

// Server listens on upgrade.sock for a successor to take over active listeners.
type Server struct {
	unixLn    *net.UnixListener
	sockPath  string
	selfInode uint64
	specs     []ListenerSpec
	listeners map[string]*net.TCPListener
	draining  chan struct{}
	drainOnce sync.Once
	closeOnce sync.Once
}

type takeoverRequest struct {
	Op      string            `json:"op"`
	PID     int               `json:"pid"`
	Version string            `json:"version"`
	Addrs   map[string]string `json:"addrs"`
}

type takeoverResponse struct {
	OK    bool     `json:"ok"`
	Error string   `json:"error,omitempty"`
	Names []string `json:"names,omitempty"`
}

type ackMessage struct {
	Op string `json:"op"`
}

// Acquire obtains all declared TCP listeners, taking over via SCM_RIGHTS if a live
// predecessor is listening on sockPath, or falling back to a cold bind otherwise.
func Acquire(ctx context.Context, sockPath string, specs []ListenerSpec, version string) (*Acquired, error) {
	if err := validateSpecs(specs); err != nil {
		return nil, err
	}
	if sockPath != "" {
		acquired, err := tryTakeover(ctx, sockPath, specs, version)
		if err == nil {
			return acquired, nil
		}
		if !errors.Is(err, errColdStart) {
			return nil, err
		}
	}
	return coldListen(ctx, sockPath, specs)
}

// Complete atomically publishes this instance's upgrade.sock and sends ACK to the predecessor.
// Call only after HTTP servers have started accepting on Acquired.Listeners.
func (a *Acquired) Complete() (*Server, error) {
	if a.done {
		return nil, errors.New("hotupgrade: already completed or aborted")
	}
	var (
		unixLn    *net.UnixListener
		selfInode uint64
		err       error
	)
	if a.sockPath != "" {
		unixLn, selfInode, err = publishUpgradeSocket(a.sockPath)
		if err != nil {
			return nil, err
		}
	}
	if a.takeoverConn != nil {
		if ackErr := sendAck(a.takeoverConn); ackErr != nil {
			if unixLn != nil {
				_ = unixLn.Close()
				removeSocketIfInodeMatches(a.sockPath, selfInode)
			}
			return nil, ackErr
		}
		_ = a.takeoverConn.Close()
		a.takeoverConn = nil
	}
	a.done = true
	return &Server{
		unixLn:    unixLn,
		sockPath:  a.sockPath,
		selfInode: selfInode,
		specs:     a.specs,
		listeners: a.tcpListeners,
		draining:  make(chan struct{}),
	}, nil
}

// Abort cancels startup before ACK, leaving any predecessor serving uninterrupted.
func (a *Acquired) Abort() {
	if a.done {
		return
	}
	a.done = true
	if a.takeoverConn != nil {
		_ = a.takeoverConn.Close()
		a.takeoverConn = nil
	}
	for _, ln := range a.Listeners {
		_ = ln.Close()
	}
}

// Draining closes once a successor has taken over listeners and sent ACK.
func (s *Server) Draining() <-chan struct{} {
	return s.draining
}

// Serve accepts handover requests on upgrade.sock until ctx is canceled or ACK completes.
func (s *Server) Serve(ctx context.Context) {
	if s == nil || s.unixLn == nil {
		<-ctx.Done()
		return
	}
	stopAccept := context.AfterFunc(ctx, func() {
		_ = s.unixLn.SetDeadline(time.Now())
	})
	defer stopAccept()

	for {
		conn, err := s.unixLn.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				continue
			}
			return
		}
		handedOver := s.handleTakeoverConn(conn)
		_ = conn.Close()
		if handedOver {
			s.drainOnce.Do(func() { close(s.draining) })
			return
		}
	}
}

// Close shuts down upgrade.sock and unlinks it only if its inode still belongs to this instance.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	var closeErr error
	s.closeOnce.Do(func() {
		if s.unixLn != nil {
			closeErr = s.unixLn.Close()
		}
		if s.sockPath != "" && s.selfInode != 0 {
			removeSocketIfInodeMatches(s.sockPath, s.selfInode)
		}
	})
	return closeErr
}

func (s *Server) handleTakeoverConn(conn *net.UnixConn) bool {
	if err := conn.SetDeadline(time.Now().Add(handoverIOTimeout)); err != nil {
		return false
	}
	if err := verifyPeerUID(conn, os.Getuid()); err != nil {
		writeReject(conn, "peer_uid_mismatch")
		return false
	}
	req, err := readTakeoverRequest(conn)
	if err != nil {
		writeReject(conn, "invalid_request")
		return false
	}
	if req.Op != opTakeover {
		writeReject(conn, "unsupported_op")
		return false
	}
	if matchErr := s.matchRequestedAddrs(req.Addrs); matchErr != nil {
		writeReject(conn, "addr_mismatch")
		return false
	}
	if sendErr := s.sendListeners(conn); sendErr != nil {
		return false
	}
	return waitForAck(conn)
}

func (s *Server) matchRequestedAddrs(requested map[string]string) error {
	if len(requested) != len(s.specs) {
		return errors.New("listener count mismatch")
	}
	for _, spec := range s.specs {
		want, ok := requested[spec.Name]
		if !ok {
			return fmt.Errorf("missing listener %s", spec.Name)
		}
		if !sameListenAddr(s.listeners[spec.Name].Addr().String(), spec.Addr, want) {
			return fmt.Errorf("addr mismatch for %s", spec.Name)
		}
	}
	return nil
}

func (s *Server) sendListeners(conn *net.UnixConn) error {
	files := make([]*os.File, 0, len(s.specs))
	fds := make([]int, 0, len(s.specs))
	names := make([]string, 0, len(s.specs))
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()

	for _, spec := range s.specs {
		file, err := s.listeners[spec.Name].File()
		if err != nil {
			return fmt.Errorf("dup listener %s: %w", spec.Name, err)
		}
		files = append(files, file)
		fds = append(fds, int(file.Fd()))
		names = append(names, spec.Name)
	}

	payload, err := json.Marshal(takeoverResponse{
		OK:    true,
		Names: names,
	})
	if err != nil {
		return fmt.Errorf("marshal response: %w", err)
	}
	payload = append(payload, '\n')
	oob := unix.UnixRights(fds...)
	n, oobn, err := conn.WriteMsgUnix(payload, oob, nil)
	if err != nil {
		return fmt.Errorf("write scm_rights: %w", err)
	}
	if n != len(payload) || oobn != len(oob) {
		return io.ErrShortWrite
	}
	return nil
}

func validateSpecs(specs []ListenerSpec) error {
	if len(specs) == 0 {
		return errors.New("hotupgrade: at least one listener spec is required")
	}
	seen := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		if spec.Name == "" || spec.Addr == "" {
			return errors.New("hotupgrade: listener name and addr must not be empty")
		}
		if _, dup := seen[spec.Name]; dup {
			return fmt.Errorf("hotupgrade: duplicate listener name %s", spec.Name)
		}
		seen[spec.Name] = struct{}{}
	}
	return nil
}

func coldListen(ctx context.Context, sockPath string, specs []ListenerSpec) (*Acquired, error) {
	var lc net.ListenConfig
	listeners := make(map[string]net.Listener, len(specs))
	tcpListeners := make(map[string]*net.TCPListener, len(specs))
	for _, spec := range specs {
		ln, err := lc.Listen(ctx, "tcp", spec.Addr)
		if err != nil {
			closeAllListeners(listeners)
			return nil, fmt.Errorf("hotupgrade: listen %s(%s): %w", spec.Name, spec.Addr, err)
		}
		tcpLn, ok := ln.(*net.TCPListener)
		if !ok {
			_ = ln.Close()
			closeAllListeners(listeners)
			return nil, fmt.Errorf("hotupgrade: %s is not a TCP listener", spec.Name)
		}
		listeners[spec.Name] = tcpLn
		tcpListeners[spec.Name] = tcpLn
	}
	return &Acquired{
		Listeners:    listeners,
		Mode:         ModeCold,
		sockPath:     sockPath,
		specs:        append([]ListenerSpec(nil), specs...),
		tcpListeners: tcpListeners,
	}, nil
}

func tryTakeover(ctx context.Context, sockPath string, specs []ListenerSpec, version string) (*Acquired, error) {
	var dialer net.Dialer
	rawConn, err := dialer.DialContext(ctx, "unix", sockPath)
	if err != nil {
		if isColdStartDialError(err) {
			return nil, errColdStart
		}
		return nil, fmt.Errorf("hotupgrade: dial %s: %w", sockPath, err)
	}
	conn, ok := rawConn.(*net.UnixConn)
	if !ok {
		_ = rawConn.Close()
		return nil, errors.New("hotupgrade: internal error: non-UnixConn")
	}
	if dlErr := conn.SetDeadline(time.Now().Add(handoverIOTimeout)); dlErr != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("hotupgrade: set deadline: %w", dlErr)
	}
	if reqErr := sendTakeoverRequest(conn, specs, version); reqErr != nil {
		_ = conn.Close()
		return nil, reqErr
	}
	listeners, tcpListeners, err := receiveListeners(conn, specs)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &Acquired{
		Listeners:    listeners,
		Mode:         ModeTakeover,
		sockPath:     sockPath,
		specs:        append([]ListenerSpec(nil), specs...),
		tcpListeners: tcpListeners,
		takeoverConn: conn,
	}, nil
}

func isColdStartDialError(err error) bool {
	return errors.Is(err, os.ErrNotExist) ||
		errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, syscall.ECONNREFUSED)
}

func sendTakeoverRequest(conn *net.UnixConn, specs []ListenerSpec, version string) error {
	addrs := make(map[string]string, len(specs))
	for _, spec := range specs {
		addrs[spec.Name] = spec.Addr
	}
	payload, err := json.Marshal(takeoverRequest{
		Op:      opTakeover,
		PID:     os.Getpid(),
		Version: version,
		Addrs:   addrs,
	})
	if err != nil {
		return fmt.Errorf("hotupgrade: encode takeover request: %w", err)
	}
	payload = append(payload, '\n')
	if _, writeErr := conn.Write(payload); writeErr != nil {
		return fmt.Errorf("hotupgrade: write takeover request: %w", writeErr)
	}
	return nil
}

func receiveListeners(conn *net.UnixConn, specs []ListenerSpec) (map[string]net.Listener, map[string]*net.TCPListener, error) {
	buf := make([]byte, maxControlPayload)
	oob := make([]byte, unix.CmsgSpace(fdByteSize*len(specs)))
	n, oobn, flags, _, err := conn.ReadMsgUnix(buf, oob)
	if err != nil {
		return nil, nil, fmt.Errorf("hotupgrade: read scm_rights: %w", err)
	}
	if flags&unix.MSG_CTRUNC != 0 {
		return nil, nil, errors.New("hotupgrade: control message truncated (MSG_CTRUNC)")
	}
	fds, parseErr := extractUnixRightsFDs(oob[:oobn])
	if parseErr != nil {
		return nil, nil, parseErr
	}
	var resp takeoverResponse
	if unmarshalErr := json.Unmarshal(bytes.TrimSpace(buf[:n]), &resp); unmarshalErr != nil {
		closeRawFDs(fds)
		return nil, nil, fmt.Errorf("hotupgrade: decode takeover response: %w", unmarshalErr)
	}
	if !resp.OK {
		closeRawFDs(fds)
		return nil, nil, fmt.Errorf("hotupgrade: predecessor rejected takeover: %s", resp.Error)
	}
	return buildRecoveredListeners(resp.Names, fds, specs)
}

func extractUnixRightsFDs(oob []byte) ([]int, error) {
	if len(oob) == 0 {
		return nil, nil
	}
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return nil, fmt.Errorf("hotupgrade: parse control message: %w", err)
	}
	var fds []int
	for _, msg := range msgs {
		parsed, rightsErr := unix.ParseUnixRights(&msg)
		if rightsErr != nil {
			continue
		}
		for _, fd := range parsed {
			syscall.CloseOnExec(fd)
			fds = append(fds, fd)
		}
	}
	return fds, nil
}

func buildRecoveredListeners(names []string, fds []int, specs []ListenerSpec) (map[string]net.Listener, map[string]*net.TCPListener, error) {
	if len(names) != len(specs) || len(fds) != len(specs) {
		closeRawFDs(fds)
		return nil, nil, fmt.Errorf("hotupgrade: fd count mismatch names=%d fds=%d want=%d", len(names), len(fds), len(specs))
	}
	specByName := make(map[string]ListenerSpec, len(specs))
	for _, spec := range specs {
		specByName[spec.Name] = spec
	}
	listeners := make(map[string]net.Listener, len(specs))
	tcpListeners := make(map[string]*net.TCPListener, len(specs))
	for idx, name := range names {
		spec, exists := specByName[name]
		if !exists {
			closeRawFDs(fds[idx:])
			closeAllListeners(listeners)
			return nil, nil, fmt.Errorf("hotupgrade: unknown listener name %s", name)
		}
		file := os.NewFile(uintptr(fds[idx]), "hotupgrade-"+name)
		ln, err := net.FileListener(file)
		_ = file.Close()
		if err != nil {
			closeRawFDs(fds[idx+1:])
			closeAllListeners(listeners)
			return nil, nil, fmt.Errorf("hotupgrade: recover listener %s: %w", name, err)
		}
		tcpLn, ok := ln.(*net.TCPListener)
		if !ok {
			_ = ln.Close()
			closeRawFDs(fds[idx+1:])
			closeAllListeners(listeners)
			return nil, nil, fmt.Errorf("hotupgrade: recovered fd %s is not a TCP listener", name)
		}
		if !sameListenAddr(tcpLn.Addr().String(), spec.Addr, spec.Addr) {
			_ = tcpLn.Close()
			closeRawFDs(fds[idx+1:])
			closeAllListeners(listeners)
			return nil, nil, fmt.Errorf("hotupgrade: recovered addr mismatch %s got=%s want=%s", name, tcpLn.Addr().String(), spec.Addr)
		}
		listeners[name] = tcpLn
		tcpListeners[name] = tcpLn
	}
	return listeners, tcpListeners, nil
}

func publishUpgradeSocket(sockPath string) (*net.UnixListener, uint64, error) {
	dir := filepath.Dir(sockPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, 0, fmt.Errorf("hotupgrade: create socket dir: %w", err)
	}
	// Keep temporary name short to stay under Unix SUN_LEN limits (104/108 bytes).
	tmpPath := filepath.Join(dir, ".u."+strconv.Itoa(os.Getpid()))
	_ = os.Remove(tmpPath)

	unixLn, err := net.ListenUnix("unix", &net.UnixAddr{Name: tmpPath, Net: "unix"})
	if err != nil {
		return nil, 0, fmt.Errorf("hotupgrade: listen temp socket %s: %w", tmpPath, err)
	}
	unixLn.SetUnlinkOnClose(false)

	if chmodErr := os.Chmod(tmpPath, 0o600); chmodErr != nil {
		_ = unixLn.Close()
		_ = os.Remove(tmpPath)
		return nil, 0, fmt.Errorf("hotupgrade: chmod socket: %w", chmodErr)
	}
	info, statErr := os.Stat(tmpPath)
	if statErr != nil {
		_ = unixLn.Close()
		_ = os.Remove(tmpPath)
		return nil, 0, fmt.Errorf("hotupgrade: stat temp socket: %w", statErr)
	}
	inode := inodeOf(info)
	if renameErr := os.Rename(tmpPath, sockPath); renameErr != nil {
		_ = unixLn.Close()
		_ = os.Remove(tmpPath)
		return nil, 0, fmt.Errorf("hotupgrade: publish %s: %w", sockPath, renameErr)
	}
	return unixLn, inode, nil
}

func sendAck(conn *net.UnixConn) error {
	if err := conn.SetDeadline(time.Now().Add(handoverIOTimeout)); err != nil {
		return fmt.Errorf("hotupgrade: set ack deadline: %w", err)
	}
	payload, err := json.Marshal(ackMessage{Op: opAck})
	if err != nil {
		return fmt.Errorf("hotupgrade: encode ack: %w", err)
	}
	payload = append(payload, '\n')
	if _, writeErr := conn.Write(payload); writeErr != nil {
		return fmt.Errorf("hotupgrade: write ack: %w", writeErr)
	}
	return nil
}

func waitForAck(conn *net.UnixConn) bool {
	line, err := readLineLimited(conn, maxControlPayload)
	if err != nil {
		return false
	}
	var msg ackMessage
	if unmarshalErr := json.Unmarshal(line, &msg); unmarshalErr != nil {
		return false
	}
	return msg.Op == opAck
}

func readTakeoverRequest(conn *net.UnixConn) (takeoverRequest, error) {
	line, err := readLineLimited(conn, maxControlPayload)
	if err != nil {
		return takeoverRequest{}, err
	}
	var req takeoverRequest
	if unmarshalErr := json.Unmarshal(line, &req); unmarshalErr != nil {
		return takeoverRequest{}, unmarshalErr
	}
	return req, nil
}

func readLineLimited(r io.Reader, limit int) ([]byte, error) {
	buf := make([]byte, 0, 256)
	chunk := make([]byte, 1)
	for len(buf) < limit {
		n, err := r.Read(chunk)
		if n > 0 {
			if chunk[0] == '\n' {
				return bytes.TrimSpace(buf), nil
			}
			buf = append(buf, chunk[0])
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(buf) > 0 {
				return bytes.TrimSpace(buf), nil
			}
			return nil, err
		}
	}
	return nil, errors.New("hotupgrade: control frame exceeds size limit")
}

func writeReject(conn *net.UnixConn, reason string) {
	payload, err := json.Marshal(takeoverResponse{
		OK:    false,
		Error: reason,
	})
	if err != nil {
		return
	}
	payload = append(payload, '\n')
	_, _ = conn.Write(payload)
}

func sameListenAddr(bound, declared, requested string) bool {
	if declared == requested {
		return true
	}
	boundAP, errB := netip.ParseAddrPort(bound)
	reqAP, errR := netip.ParseAddrPort(requested)
	if errB == nil && errR == nil {
		return boundAP == reqAP
	}
	return bound == requested
}

func inodeOf(info os.FileInfo) uint64 {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0
	}
	return st.Ino
}

func removeSocketIfInodeMatches(sockPath string, selfInode uint64) {
	info, err := os.Stat(sockPath)
	if err != nil {
		return
	}
	if inodeOf(info) == selfInode {
		_ = os.Remove(sockPath)
	}
}

func closeAllListeners(listeners map[string]net.Listener) {
	for _, ln := range listeners {
		_ = ln.Close()
	}
}

func closeRawFDs(fds []int) {
	for _, fd := range fds {
		_ = syscall.Close(fd)
	}
}

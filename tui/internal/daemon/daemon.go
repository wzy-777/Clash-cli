//go:build unix && !solaris && !aix

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/chen08209/flclash-tui/internal/control"
	"github.com/chen08209/flclash-tui/internal/coreclient"
)

const (
	maxConnections        = 32
	drainTimeout          = 2 * time.Second
	rejectionWriteTimeout = time.Second
)

type Server struct {
	socketPath string
	dataDir    string
	prepare    func() error

	rpc   *control.Server
	slots chan struct{}

	mu      sync.Mutex
	addr    net.Addr
	running bool
	conns   map[net.Conn]struct{}
	connWG  sync.WaitGroup

	ready     chan struct{}
	readyOnce sync.Once
}

func New(config Config) (*Server, error) {
	if err := checkPlatform(); err != nil {
		return nil, err
	}
	if config.DataDir == "" {
		return nil, errors.New("daemon: data directory is required")
	}
	if !filepath.IsAbs(config.DataDir) {
		return nil, errors.New("daemon: data directory must be absolute")
	}
	if config.Backend == nil {
		return nil, errors.New("daemon: backend is required")
	}
	socketPath := config.SocketPath
	if socketPath == "" {
		var err error
		socketPath, err = DefaultSocketPath(config.DataDir)
		if err != nil {
			return nil, err
		}
	}
	if !filepath.IsAbs(socketPath) {
		return nil, errors.New("daemon: socket path must be absolute")
	}
	return &Server{
		socketPath: filepath.Clean(socketPath),
		dataDir:    filepath.Clean(config.DataDir),
		prepare:    config.Prepare,
		rpc:        control.NewServer(config.Backend),
		slots:      make(chan struct{}, maxConnections),
		conns:      map[net.Conn]struct{}{},
		ready:      make(chan struct{}),
	}, nil
}

func (s *Server) Ready() <-chan struct{} {
	return s.ready
}

func DefaultSocketPath(dataDir string) (string, error) {
	if dataDir == "" {
		return "", errors.New("daemon: data directory is required")
	}
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return "", fmt.Errorf("daemon: resolve data directory: %w", err)
	}
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); usableRuntimeDir(runtimeDir) {
		return filepath.Join(runtimeDir, "flclash-tui", SocketName), nil
	}
	return filepath.Join(absolute, SocketName), nil
}

func usableRuntimeDir(dir string) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	if info.Mode().Perm()&0o002 != 0 {
		return false
	}
	return ownedByCurrentUID(info)
}

func (s *Server) SocketPath() string {
	return s.socketPath
}

func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

func (s *Server) Broadcast(event coreclient.Event) {
	s.rpc.Broadcast(event)
}

func (s *Server) Run(ctx context.Context) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return errors.New("daemon: server is already running")
	}
	s.running = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	socketDir := filepath.Dir(s.socketPath)
	if err := ensureSocketDir(socketDir); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return fmt.Errorf("daemon: create data directory: %w", err)
	}
	instance, err := acquireInstanceLock(filepath.Join(s.dataDir, LockName))
	if err != nil {
		return err
	}
	defer instance.release()

	if err := removeStaleSocket(s.socketPath); err != nil {
		return err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: s.socketPath, Net: "unix"})
	if err != nil {
		return fmt.Errorf("daemon: listen on %s: %w", s.socketPath, err)
	}
	defer func() {
		_ = listener.Close()
		_ = os.Remove(s.socketPath)
	}()
	if err := os.Chmod(s.socketPath, 0o600); err != nil {
		return fmt.Errorf("daemon: set socket mode: %w", err)
	}

	s.mu.Lock()
	s.addr = listener.Addr()
	s.mu.Unlock()
	if s.prepare != nil {
		if err := s.prepare(); err != nil {
			return err
		}
	}
	s.readyOnce.Do(func() { close(s.ready) })
	defer func() {
		s.mu.Lock()
		s.addr = nil
		s.mu.Unlock()
	}()

	watcherDone := make(chan struct{})
	defer close(watcherDone)
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	s.rpc.Resume()
	s.rpc.SetShutdown(cancelRun)
	defer s.rpc.SetShutdown(nil)
	go func() {
		select {
		case <-runCtx.Done():
			_ = listener.Close()
		case <-watcherDone:
		}
	}()

	acceptErr := s.acceptLoop(listener)
	s.drainConnections()
	s.rpc.Wait()
	if runCtx.Err() != nil {
		return nil
	}
	if acceptErr != nil {
		return fmt.Errorf("daemon: accept on %s: %w", s.socketPath, acceptErr)
	}
	return nil
}

func (s *Server) acceptLoop(listener *net.UnixListener) error {
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			return err
		}
		if !s.acquireSlot() {
			rejectConnection(conn, "daemon: too many connections")
			continue
		}
		s.connWG.Add(1)
		go func() {
			defer s.connWG.Done()
			defer s.releaseSlot()
			s.serveConn(conn)
		}()
	}
}

func (s *Server) serveConn(conn *net.UnixConn) {
	if err := checkPeer(conn); err != nil {
		rejectConnection(conn, err.Error())
		return
	}
	s.trackConn(conn, true)
	defer s.trackConn(conn, false)
	_ = s.rpc.ServeConn(conn)
}

func checkPeer(conn *net.UnixConn) error {
	uid, err := peerUID(conn)
	if err != nil {
		return fmt.Errorf("daemon: read peer credentials: %w", err)
	}
	if euid := uint32(os.Geteuid()); uid != euid {
		return fmt.Errorf("daemon: peer uid %d does not match daemon uid %d", uid, euid)
	}
	return nil
}

func rejectConnection(conn net.Conn, message string) {
	_ = conn.SetWriteDeadline(time.Now().Add(rejectionWriteTimeout))
	data, err := json.Marshal(message)
	if err == nil {
		payload, marshalErr := json.Marshal(control.EventBatch{
			Method:    control.EventMethod,
			Arguments: []coreclient.Event{{Type: EventTypeDaemonError, Data: data}},
		})
		if marshalErr == nil {
			_ = control.WriteFrame(conn, payload)
		}
	}
	_ = conn.Close()
}

func (s *Server) acquireSlot() bool {
	select {
	case s.slots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *Server) releaseSlot() {
	<-s.slots
}

func (s *Server) trackConn(conn net.Conn, add bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		s.conns[conn] = struct{}{}
		return
	}
	delete(s.conns, conn)
}

func (s *Server) drainConnections() {
	done := make(chan struct{})
	go func() {
		s.connWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return
	case <-time.After(drainTimeout):
	}
	s.closeConnections()
	select {
	case <-done:
	case <-time.After(drainTimeout):
	}
}

func (s *Server) closeConnections() {
	s.mu.Lock()
	conns := make([]net.Conn, 0, len(s.conns))
	for conn := range s.conns {
		conns = append(conns, conn)
	}
	s.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

func Dial(socketPath string) (*control.Client, error) {
	return DialConfig{SocketPath: socketPath}.Dial()
}

func Stop(socketPath string) error {
	if !filepath.IsAbs(socketPath) {
		return errors.New("daemon: socket path must be absolute")
	}
	client, err := DialConfig{SocketPath: socketPath, Timeout: 5 * time.Second}.Dial()
	if err != nil {
		if errors.Is(err, ErrNotRunning) {
			return ErrNotRunning
		}
		return err
	}
	defer client.Close()
	var result struct {
		ShuttingDown bool `json:"shutting_down"`
	}
	if err := client.Call(control.MethodDaemonShutdown, nil, &result); err != nil {
		return fmt.Errorf("daemon: request shutdown: %w", err)
	}
	if !result.ShuttingDown {
		return errors.New("daemon: shutdown was not accepted")
	}
	_ = client.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Lstat(socketPath); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("daemon: shutdown was accepted but the socket is still present")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func StopDataDir(dataDir, socketPath string) error {
	if err := Stop(socketPath); err != nil {
		return err
	}
	if dataDir == "" {
		return nil
	}
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	lockPath := filepath.Join(absolute, LockName)
	deadline := time.Now().Add(5 * time.Second)
	for {
		file, err := os.OpenFile(lockPath, os.O_RDWR, 0)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return nil
		case err != nil:
			return fmt.Errorf("daemon: inspect lock %s: %w", lockPath, err)
		}
		err = flock(file, syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			_ = flock(file, syscall.LOCK_UN)
			_ = file.Close()
			return nil
		}
		_ = file.Close()
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return fmt.Errorf("daemon: lock %s: %w", lockPath, err)
		}
		if time.Now().After(deadline) {
			return errors.New("daemon: shutdown was accepted but the instance lock is still held")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (c DialConfig) Dial() (*control.Client, error) {
	if c.SocketPath == "" {
		return nil, errors.New("daemon: socket path is required")
	}
	if err := verifyDaemonSocket(c.SocketPath); err != nil {
		return nil, err
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	conn, err := net.DialTimeout("unix", c.SocketPath, timeout)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("%w: %v", ErrNotRunning, err)
		}
		return nil, fmt.Errorf("daemon: connect to %s: %w", c.SocketPath, err)
	}
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		_ = conn.Close()
		return nil, errors.New("daemon: listener is not a Unix socket")
	}
	uid, err := peerUID(unixConn)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("daemon: verify daemon credentials: %w", err)
	}
	if uid != uint32(os.Geteuid()) {
		_ = conn.Close()
		return nil, fmt.Errorf("daemon: peer uid %d does not match the current uid", uid)
	}
	return control.NewClient(conn, c.ResponseDir), nil
}

func verifyDaemonSocket(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %v", ErrNotRunning, err)
		}
		return fmt.Errorf("daemon: inspect socket %s: %w", path, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("daemon: %s is not a socket", path)
	}
	if info.Mode().Perm() != 0o600 {
		return fmt.Errorf("daemon: socket %s has mode %04o, want 0600", path, info.Mode().Perm())
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("daemon: socket %s is not owned by the current user", path)
	}
	directory := filepath.Dir(path)
	dirInfo, err := os.Lstat(directory)
	if err != nil {
		return fmt.Errorf("daemon: inspect socket directory: %w", err)
	}
	if !dirInfo.IsDir() || dirInfo.Mode().Perm() != 0o700 {
		return fmt.Errorf("daemon: socket directory %s must be 0700", directory)
	}
	if stat, ok := dirInfo.Sys().(*syscall.Stat_t); ok && stat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("daemon: socket directory %s is not owned by the current user", directory)
	}
	return nil
}

func ensureSocketDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("daemon: create socket directory %s: %w", dir, err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("daemon: inspect socket directory %s: %w", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("daemon: socket directory %s is a symlink", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("daemon: socket directory %s is not a directory", dir)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		return fmt.Errorf("daemon: socket directory %s has mode %04o, want 0700", dir, mode)
	}
	if !ownedByCurrentUID(info) {
		return fmt.Errorf("daemon: socket directory %s is owned by another user", dir)
	}
	return nil
}

func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("daemon: inspect socket %s: %w", path, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("daemon: %s exists and is not a socket", path)
	}
	if !ownedByCurrentUID(info) {
		return fmt.Errorf("daemon: socket %s is owned by another user", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("daemon: remove stale socket %s: %w", path, err)
	}
	return nil
}

type instanceLock struct {
	file *os.File
}

func acquireInstanceLock(path string) (*instanceLock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("daemon: open lock file %s: %w", path, err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("daemon: set lock file mode: %w", err)
	}
	if err := flock(file, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		pid := readLockPID(file)
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, &AlreadyRunningError{PID: pid}
		}
		return nil, fmt.Errorf("daemon: lock %s: %w", path, err)
	}
	if err := writeLockPID(file); err != nil {
		_ = flock(file, syscall.LOCK_UN)
		_ = file.Close()
		return nil, fmt.Errorf("daemon: write lock file %s: %w", path, err)
	}
	return &instanceLock{file: file}, nil
}

func flock(file *os.File, how int) error {
	for {
		err := syscall.Flock(int(file.Fd()), how)
		if err != syscall.EINTR {
			return err
		}
	}
}

func writeLockPID(file *os.File) error {
	if err := file.Truncate(0); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err := file.WriteString(strconv.Itoa(os.Getpid()) + "\n")
	return err
}

func readLockPID(file *os.File) int {
	data := make([]byte, 32)
	n, _ := file.ReadAt(data, 0)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data[:n])))
	if err != nil {
		return 0
	}
	return pid
}

func (l *instanceLock) release() {
	_ = flock(l.file, syscall.LOCK_UN)
	_ = l.file.Close()
}

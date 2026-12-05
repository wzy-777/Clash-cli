package coreclient

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The helper admits a core only at this directory with this layout.
const remoteRuntimeDirName = "flclash-tui"

var errPeerCredentialsUnavailable = errors.New("coreclient: peer credentials are unavailable on this platform")

type RemoteTimeouts struct {
	Accept       time.Duration
	Write        time.Duration
	Default      time.Duration
	SetupConfig  time.Duration
	TestDelay    time.Duration
	ServiceCheck time.Duration
}

func (t RemoteTimeouts) withDefaults() RemoteTimeouts {
	if t.Accept <= 0 {
		t.Accept = 10 * time.Second
	}
	if t.Write <= 0 {
		t.Write = 10 * time.Second
	}
	if t.Default <= 0 {
		t.Default = 30 * time.Second
	}
	if t.SetupConfig <= 0 {
		t.SetupConfig = 2 * time.Minute
	}
	if t.TestDelay <= 0 {
		t.TestDelay = time.Minute
	}
	if t.ServiceCheck <= 0 {
		t.ServiceCheck = 2 * time.Minute
	}
	return t
}

type RemoteConfig struct {
	DataDir    string
	RuntimeDir string
	SessionID  string
	CorePID    int
	Timeouts   RemoteTimeouts
	// PeerCheck replaces the default uid and pid check; nil requires the
	// current effective uid and CorePID.
	PeerCheck func(uid, pid uint32) error
}

type RemoteClient struct {
	dataDir     string
	responseDir string
	runtimeDir  string
	socketPath  string
	corePID     int
	timeouts    RemoteTimeouts
	peerCheck   func(uid, pid uint32) error

	mu        sync.Mutex
	closed    bool
	conn      net.Conn
	listener  *net.UnixListener
	pending   map[string]chan remoteReply
	events    chan []Event
	done      chan struct{}
	writeOnce sync.Mutex
	closeOnce sync.Once
	nextID    atomic.Uint64
}

func NewRemote(config RemoteConfig) (*RemoteClient, error) {
	if config.DataDir == "" {
		return nil, errors.New("coreclient: data directory is required")
	}
	if config.RuntimeDir == "" || !filepath.IsAbs(config.RuntimeDir) {
		return nil, errors.New("coreclient: runtime directory must be an absolute path")
	}
	if !validRemoteSession(config.SessionID) {
		return nil, errors.New("coreclient: session id must be 32 lowercase hex characters")
	}
	if config.CorePID < 0 {
		return nil, errors.New("coreclient: core pid must not be negative")
	}
	dataDir, err := filepath.Abs(config.DataDir)
	if err != nil {
		return nil, fmt.Errorf("coreclient: resolve data directory: %w", err)
	}
	runtimeDir := filepath.Clean(config.RuntimeDir)
	return &RemoteClient{
		dataDir:     dataDir,
		responseDir: filepath.Join(dataDir, "responses"),
		runtimeDir:  runtimeDir,
		socketPath:  filepath.Join(runtimeDir, remoteRuntimeDirName, "core-"+config.SessionID+".sock"),
		corePID:     config.CorePID,
		timeouts:    config.Timeouts.withDefaults(),
		peerCheck:   config.PeerCheck,
		pending:     make(map[string]chan remoteReply),
		events:      make(chan []Event, remoteEventQueueSize),
		done:        make(chan struct{}),
	}, nil
}

func validRemoteSession(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, char := range id {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func (c *RemoteClient) SocketPath() string {
	return c.socketPath
}

// SetCorePID records the helper's pid before Accept verifies the peer.
func (c *RemoteClient) SetCorePID(pid int) error {
	if pid <= 0 {
		return errors.New("coreclient: core pid must be positive")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		return errors.New("coreclient: the core is already connected")
	}
	c.corePID = pid
	return nil
}

func (c *RemoteClient) Events() <-chan []Event {
	return c.events
}

func (c *RemoteClient) Done() <-chan struct{} {
	return c.done
}

func (c *RemoteClient) Listen() error {
	if !peerCredentialsAvailable {
		return errPeerCredentialsUnavailable
	}
	c.mu.Lock()
	busy := c.listener != nil || c.conn != nil || c.closed
	c.mu.Unlock()
	if busy {
		return errors.New("coreclient: remote client is already listening or closed")
	}
	if err := c.prepareRuntimeDir(); err != nil {
		return err
	}
	if err := c.sweepStaleSockets(); err != nil {
		return err
	}
	if err := c.removeStaleSocket(); err != nil {
		return err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: c.socketPath, Net: "unix"})
	if err != nil {
		return fmt.Errorf("coreclient: listen on %s: %w", c.socketPath, err)
	}
	if err := os.Chmod(c.socketPath, 0o600); err != nil {
		_ = listener.Close()
		_ = os.Remove(c.socketPath)
		return fmt.Errorf("coreclient: set core socket mode: %w", err)
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = listener.Close()
		return errors.New("coreclient: remote client is closed")
	}
	c.listener = listener
	c.mu.Unlock()
	return nil
}

func (c *RemoteClient) sweepStaleSockets() error {
	directory := filepath.Dir(c.socketPath)
	entries, err := os.ReadDir(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("coreclient: scan runtime directory: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "core-") || !strings.HasSuffix(name, ".sock") {
			continue
		}
		path := filepath.Join(directory, name)
		if path == c.socketPath {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSocket == 0 || checkRuntimeOwner(info) != nil {
			continue
		}
		conn, err := net.DialTimeout("unix", path, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			continue
		}
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(path)
		}
	}
	return nil
}

func (c *RemoteClient) removeStaleSocket() error {
	info, err := os.Lstat(c.socketPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("coreclient: inspect core socket: %w", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("coreclient: %s exists and is not a socket", c.socketPath)
	}
	if err := checkRuntimeOwner(info); err != nil {
		return err
	}
	if err := os.Remove(c.socketPath); err != nil {
		return fmt.Errorf("coreclient: remove stale core socket: %w", err)
	}
	return nil
}

func (c *RemoteClient) prepareRuntimeDir() error {
	dir := filepath.Dir(c.socketPath)
	created := false
	if err := os.Mkdir(dir, 0o700); err == nil {
		created = true
	} else if !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("coreclient: create runtime directory: %w", err)
	}
	if created {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("coreclient: set runtime directory mode: %w", err)
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("coreclient: inspect runtime directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("coreclient: runtime path %s is not a directory", dir)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		return fmt.Errorf("coreclient: runtime directory %s has mode %04o, want 0700", dir, mode)
	}
	return checkRuntimeOwner(info)
}

func (c *RemoteClient) Accept() error {
	c.mu.Lock()
	listener := c.listener
	c.mu.Unlock()
	if listener == nil {
		return errors.New("coreclient: core listener is not created")
	}
	if err := listener.SetDeadline(time.Now().Add(c.timeouts.Accept)); err != nil {
		return fmt.Errorf("coreclient: set accept deadline: %w", err)
	}
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			return fmt.Errorf("coreclient: accept core connection: %w", err)
		}
		uid, pid, err := peerCredentials(conn)
		if err == nil {
			err = c.checkPeer(uid, pid)
		}
		if err != nil {
			_ = conn.Close()
			continue
		}
		_ = listener.SetDeadline(time.Time{})
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			_ = conn.Close()
			return &Error{Code: codeTransportDisconnected, Message: "remote client is closed"}
		}
		c.conn = conn
		if c.listener == listener {
			c.listener = nil
		}
		c.mu.Unlock()
		_ = listener.Close()
		go c.readLoop(conn)
		return nil
	}
}

func (c *RemoteClient) checkPeer(uid, pid uint32) error {
	if c.peerCheck != nil {
		return c.peerCheck(uid, pid)
	}
	if euid := uint32(os.Geteuid()); uid != euid {
		return fmt.Errorf("coreclient: core connected with uid %d, want %d", uid, euid)
	}
	c.mu.Lock()
	want := c.corePID
	c.mu.Unlock()
	if pid != uint32(want) {
		return fmt.Errorf("coreclient: core connected with pid %d, want %d", pid, want)
	}
	return nil
}

func (c *RemoteClient) Close() {
	c.terminate("remote transport closed", nil)
}

func (c *RemoteClient) Shutdown() {
	c.Close()
}

func (c *RemoteClient) terminate(reason string, cause error) {
	c.closeOnce.Do(func() {
		message := reason
		if cause != nil {
			message += ": " + cause.Error()
		}
		c.mu.Lock()
		c.closed = true
		pending := c.pending
		c.pending = nil
		conn := c.conn
		c.conn = nil
		listener := c.listener
		c.listener = nil
		events := c.events
		c.mu.Unlock()

		if conn != nil {
			_ = conn.Close()
		}
		if listener != nil {
			_ = listener.Close()
		}
		_ = os.Remove(c.socketPath)

		failure := &Error{Code: codeTransportDisconnected, Message: message}
		for _, reply := range pending {
			reply <- remoteReply{err: failure}
		}
		close(events)
		close(c.done)
	})
}

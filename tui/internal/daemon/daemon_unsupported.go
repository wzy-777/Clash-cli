//go:build !unix || solaris || aix

package daemon

import (
	"context"
	"net"

	"github.com/chen08209/flclash-tui/internal/control"
	"github.com/chen08209/flclash-tui/internal/coreclient"
)

type Server struct{}

func New(Config) (*Server, error) {
	return nil, ErrUnsupported
}

func DefaultSocketPath(string) (string, error) {
	return "", ErrUnsupported
}

func (s *Server) Run(context.Context) error {
	return ErrUnsupported
}

func (s *Server) SocketPath() string {
	return ""
}

func (s *Server) Addr() net.Addr {
	return nil
}

func (s *Server) Ready() <-chan struct{} {
	return nil
}

func (s *Server) Broadcast(coreclient.Event) {}

func Dial(string) (*control.Client, error) {
	return nil, ErrUnsupported
}

func Stop(string) error {
	return ErrUnsupported
}

func StopDataDir(string, string) error {
	return ErrUnsupported
}

func (c DialConfig) Dial() (*control.Client, error) {
	return nil, ErrUnsupported
}

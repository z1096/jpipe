package server

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"
)

// Server wraps an http.Server with a graceful shutdown.
type Server struct {
	httpSrv *http.Server
	listen  net.Listener
}

// Start binds and begins serving. It returns immediately; check Done() to
// know when shutdown finished.
func Start(bind string, port int, h http.Handler) (*Server, error) {
	addr := net.JoinHostPort(bind, itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			logrus.WithError(err).Error("http server failed")
		}
	}()
	return &Server{httpSrv: srv, listen: ln}, nil
}

// Addr returns the actual bound address (useful for tests).
func (s *Server) Addr() string { return s.listen.Addr().String() }

// Shutdown attempts a graceful close.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpSrv.Shutdown(ctx)
}

func itoa(i int) string {
	// Avoid importing strconv just for one int -> string.
	if i == 0 {
		return "0"
	}
	neg := false
	if i < 0 {
		neg = true
		i = -i
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}

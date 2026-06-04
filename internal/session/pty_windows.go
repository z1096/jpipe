//go:build windows
// +build windows

package session

import (
	"fmt"
	"sync"

	"github.com/UserExistsError/conpty"
	"golang.org/x/sys/windows"
)

func init() {
	startPTY = startWindowsPTY
}

// startWindowsPTY launches `program` with `args` attached to a Windows
// pseudo-console (ConPTY). Requires Windows 10 build 17763+.
func startWindowsPTY(program string, args []string) (ptyProc, error) {
	if !conpty.IsConPtyAvailable() {
		return nil, fmt.Errorf("pty_windows: %w", conpty.ErrConPtyUnsupported)
	}
	cmdline := windows.ComposeCommandLine(append([]string{program}, args...))
	c, err := conpty.Start(cmdline)
	if err != nil {
		return nil, fmt.Errorf("pty_windows: start: %w", err)
	}
	return &windowsPTY{c: c}, nil
}

// windowsPTY wraps *conpty.ConPty. Its Close() closes the pseudo-console,
// which terminates the attached child process (per ConPTY semantics).
type windowsPTY struct {
	c         *conpty.ConPty
	closeOnce sync.Once
}

func (p *windowsPTY) Read(b []byte) (int, error)  { return p.c.Read(b) }
func (p *windowsPTY) Write(b []byte) (int, error) { return p.c.Write(b) }

func (p *windowsPTY) Close() error {
	p.closeOnce.Do(func() {
		_ = p.c.Close()
	})
	return nil
}

func (p *windowsPTY) Pid() int { return p.c.Pid() }

//go:build !windows
// +build !windows

package session

import (
	"fmt"
	"os"
	"os/exec"
	"sync"

	"github.com/creack/pty"
)

func init() {
	startPTY = startUnixPTY
}

func startUnixPTY(program string, args []string) (ptyProc, error) {
	cmd := exec.Command(program, args...)
	f, err := pty.Start(cmd)
	if err != nil {
		return nil, fmt.Errorf("pty_unix: start: %w", err)
	}
	return &unixPTY{cmd: cmd, f: f}, nil
}

// unixPTY wraps creack/pty's master-side *os.File together with its child Cmd
// so Close() can both release the PTY and reap the child.
type unixPTY struct {
	cmd       *exec.Cmd
	f         *os.File
	closeOnce sync.Once
}

func (p *unixPTY) Read(b []byte) (int, error)  { return p.f.Read(b) }
func (p *unixPTY) Write(b []byte) (int, error) { return p.f.Write(b) }

func (p *unixPTY) Close() error {
	p.closeOnce.Do(func() {
		_ = p.f.Close()
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
			// Reap to avoid zombies.
			_, _ = p.cmd.Process.Wait()
		}
	})
	return nil
}

func (p *unixPTY) Pid() int {
	if p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

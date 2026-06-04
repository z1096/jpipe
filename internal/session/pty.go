package session

import "io"

// ptyProc is a PTY-attached subprocess, abstracting the platform PTY backend.
// On Unix, the implementation in pty_unix.go uses creack/pty + os/exec.
// On Windows, pty_windows.go uses the ConPTY API.
//
// Close releases the PTY handles AND terminates the child process; it must
// be idempotent and safe to call from any goroutine.
type ptyProc interface {
	io.ReadWriteCloser
	// Pid returns the OS process id of the child, for logging only.
	Pid() int
}

// startPTY spawns `program` with `args` attached to a PTY. The concrete
// implementation is installed by pty_unix.go (init) or pty_windows.go (init).
//
// Unit tests in the same package can swap this variable temporarily.
var startPTY func(program string, args []string) (ptyProc, error)

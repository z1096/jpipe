//go:build windows
// +build windows

package session

import "errors"

func init() {
	startPTY = startWindowsPTYStub
}

// startWindowsPTYStub is the placeholder Windows backend. Commit 2 replaces
// this with a real ConPTY-based implementation.
func startWindowsPTYStub(program string, args []string) (ptyProc, error) {
	return nil, errors.New("pty_windows: ConPTY backend not yet wired (commit 2)")
}

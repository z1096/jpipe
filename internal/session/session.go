package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/creack/pty"
	"github.com/sirupsen/logrus"
)

// SessionConfig is the immutable settings a Session is born with.
type SessionConfig struct {
	// Program is the executable to spawn. In production it's "ssh"; in
	// tests it's the fakejs binary.
	Program string
	// Args are passed to Program. In production it's [ssh_alias]; in tests
	// it's [menu_prompt].
	Args []string
	// MenuPrompt is the string we wait for after spawn (e.g. "Opt> ").
	MenuPrompt string
	// Asset is the name we send after seeing the menu prompt.
	Asset string
	// SpawnTimeout is the wall-clock budget for getting from INIT to READY.
	SpawnTimeout time.Duration
	// OutputMax is the per-exec maximum bytes captured. Beyond this the
	// result is marked Truncated and excess is discarded.
	OutputMax int64
}

// ExecResult is the outcome of one Exec call.
type ExecResult struct {
	Stdout    string
	ExitCode  int
	Truncated bool
}

// Session owns one ssh-spawned PTY and serializes Exec calls onto it.
//
// A single long-lived reader goroutine (started in NewSession) drains the
// PTY into readCh. driveSpawn and Exec consume that channel. execMu
// serializes concurrent Exec callers; since the reader is shared, only
// one Exec is active at a time and it gets exclusive access to readCh.
type Session struct {
	cfg      SessionConfig
	sentinel *Sentinel

	cmd *exec.Cmd
	pty *os.File

	readCh   chan readChunk
	closedCh chan struct{}

	execMu sync.Mutex // serializes Exec calls

	stateMu sync.Mutex
	state   State

	log *logrus.Entry
}

// NewSession spawns the subprocess, drives it through INIT → AT_MENU →
// READY, and returns when ready or fails with the error from any stage.
func NewSession(ctx context.Context, cfg SessionConfig) (*Session, error) {
	if cfg.Program == "" {
		return nil, errors.New("session: Program required")
	}
	if cfg.MenuPrompt == "" {
		return nil, errors.New("session: MenuPrompt required")
	}
	if cfg.Asset == "" {
		return nil, errors.New("session: Asset required")
	}
	if cfg.SpawnTimeout <= 0 {
		cfg.SpawnTimeout = 30 * time.Second
	}
	if cfg.OutputMax <= 0 {
		cfg.OutputMax = 10 * 1024 * 1024
	}

	s := &Session{
		cfg:      cfg,
		sentinel: NewSentinel(),
		state:    StateInit,
		readCh:   make(chan readChunk, 8),
		closedCh: make(chan struct{}),
		log: logrus.WithFields(logrus.Fields{
			"component": "session",
			"asset":     cfg.Asset,
		}),
	}

	cmd := exec.Command(cfg.Program, cfg.Args...)
	p, err := pty.Start(cmd)
	if err != nil {
		return nil, fmt.Errorf("session: pty.Start: %w", err)
	}
	s.cmd = cmd
	s.pty = p
	go s.readerLoop()

	spawnCtx, cancel := context.WithTimeout(ctx, cfg.SpawnTimeout)
	defer cancel()
	if err := s.driveSpawn(spawnCtx); err != nil {
		_ = s.Close()
		return nil, err
	}
	s.setState(StateReady)
	return s, nil
}

// driveSpawn handles INIT → AT_MENU → READY.
func (s *Session) driveSpawn(ctx context.Context) error {
	// Wait for the menu prompt.
	if err := s.readUntil(ctx, []byte(s.cfg.MenuPrompt), 64*1024); err != nil {
		return fmt.Errorf("menu_not_found: %w", err)
	}
	s.setState(StateAtMenu)

	// Send the asset name, then emit a probe so we know the shell is ready.
	probe := "__JPIPE_READY_" + s.sentinel.Token() + "__"
	payload := s.cfg.Asset + "\necho " + probe + "\n"
	if _, err := s.pty.Write([]byte(payload)); err != nil {
		return fmt.Errorf("shell_not_ready: write asset/probe: %w", err)
	}
	if err := s.readUntil(ctx, []byte(probe), 256*1024); err != nil {
		return fmt.Errorf("shell_not_ready: %w", err)
	}
	// Drain any post-probe bytes left in readCh (typically bash's "$ " prompt)
	// so they don't bleed into the first Exec's accumulator.
	s.drainReadCh()
	return nil
}

// readUntil drains s.readCh until needle appears, ctx expires, or bytesCap
// is exceeded. Returned err is non-nil only on timeout / EOF / cap.
//
// Must not run concurrently with another consumer of readCh. In Exec the
// caller holds execMu; during construction (driveSpawn) no other consumer
// exists yet.
func (s *Session) readUntil(ctx context.Context, needle []byte, bytesCap int) error {
	var buf bytes.Buffer
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case rc, ok := <-s.readCh:
			if !ok {
				return io.EOF
			}
			if rc.err != nil {
				return rc.err
			}
			buf.Write(rc.b)
			if bytes.Contains(buf.Bytes(), needle) {
				return nil
			}
			if buf.Len() > bytesCap {
				return fmt.Errorf("readUntil: cap exceeded (%d > %d)", buf.Len(), bytesCap)
			}
		}
	}
}

type readChunk struct {
	b   []byte
	err error
}

// drainReadCh non-blockingly pulls any currently-available bytes out of
// readCh and discards them. Used after driveSpawn to drop the shell's
// prompt residue before the first Exec begins reading.
func (s *Session) drainReadCh() {
	for {
		select {
		case _, ok := <-s.readCh:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

// readerLoop is the single long-lived goroutine that pumps pty bytes into
// s.readCh. Started once by NewSession. Returns when pty.Read errors
// (typically when Close() closes the PTY).
func (s *Session) readerLoop() {
	defer close(s.readCh)
	buf := make([]byte, 4096)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			cp := make([]byte, n)
			copy(cp, buf[:n])
			// If Close was called, stop forwarding.
			select {
			case <-s.closedCh:
				return
			case s.readCh <- readChunk{b: cp}:
			}
		}
		if err != nil {
			select {
			case <-s.closedCh:
				return
			case s.readCh <- readChunk{err: err}:
			}
			return
		}
	}
}

// State returns the current lifecycle state.
func (s *Session) State() State {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.state
}

func (s *Session) setState(st State) {
	s.stateMu.Lock()
	s.state = st
	s.stateMu.Unlock()
}

// Exec runs one shell-line command on this session and returns the result.
// Concurrent callers are serialized.
//
// timeout must be positive; zero or negative means the context is already
// expired before the first byte is written.
//
// When ExecResult.Truncated is true, the returned Stdout is the tail of the
// actual output — the head has been dropped to stay within OutputMax.
//
// On any error here (timeout, pty broken, sentinel parse failure) the
// session transitions to StateDead and must be discarded by the caller.
func (s *Session) Exec(ctx context.Context, cmd string, timeout time.Duration) (*ExecResult, error) {
	if s.State() == StateDead {
		return nil, errors.New("exec: session is dead")
	}
	s.execMu.Lock()
	defer s.execMu.Unlock()

	s.setState(StateExecuting)
	defer func() {
		// Only bounce back to Ready if we're still Executing — Close() may have
		// marked us Dead while we were running. Hold stateMu across the
		// test-and-set so Close cannot race us.
		s.stateMu.Lock()
		if s.state == StateExecuting {
			s.state = StateReady
		}
		s.stateMu.Unlock()
	}()

	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	execCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	wrapped := s.sentinel.WrapCommand(cmd)
	if _, err := s.pty.Write([]byte(wrapped)); err != nil {
		s.setState(StateDead)
		return nil, fmt.Errorf("exec: write: %w", err)
	}

	// Drain s.readCh until sentinel marker appears or budget is hit.
	// execMu held above guarantees we're the only consumer of readCh.
	var acc bytes.Buffer
	truncated := false
	for {
		select {
		case <-execCtx.Done():
			s.setState(StateDead)
			return nil, fmt.Errorf("exec: timeout: %w", execCtx.Err())
		case rc, ok := <-s.readCh:
			if !ok {
				s.setState(StateDead)
				return nil, errors.New("exec: pty closed mid-command")
			}
			if rc.err != nil {
				s.setState(StateDead)
				return nil, fmt.Errorf("exec: pty read: %w", rc.err)
			}
			acc.Write(rc.b)

			stdout, code, done, err := s.sentinel.ParseOutput(acc.Bytes(), true)
			if err != nil {
				s.setState(StateDead)
				return nil, fmt.Errorf("exec: sentinel parse: %w", err)
			}
			if done {
				if int64(len(stdout)) > s.cfg.OutputMax {
					stdout = stdout[:s.cfg.OutputMax]
					truncated = true
				}
				return &ExecResult{
					Stdout:    stdout,
					ExitCode:  code,
					Truncated: truncated,
				}, nil
			}
			// Not done yet — soft cap excess in buffer to limit memory
			if int64(acc.Len()) > s.cfg.OutputMax*2 {
				// Keep only the tail; we still need enough to find the marker.
				tail := acc.Bytes()[acc.Len()-int(s.cfg.OutputMax)/2:]
				acc.Reset()
				acc.Write(tail)
				truncated = true
			}
		}
	}
}

// Close kills the subprocess and releases the PTY. Idempotent.
func (s *Session) Close() error {
	s.stateMu.Lock()
	if s.state == StateDead {
		s.stateMu.Unlock()
		return nil
	}
	s.state = StateDead
	s.stateMu.Unlock()

	// Signal the reader goroutine to stop forwarding.
	select {
	case <-s.closedCh:
	default:
		close(s.closedCh)
	}

	if s.pty != nil {
		_ = s.pty.Close()
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		// Reap to avoid zombies.
		_, _ = s.cmd.Process.Wait()
	}
	return nil
}

package session

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Sentinel marks the boundary between a command's output and the prompt
// that follows. Each session gets one Sentinel with a unique token.
//
// The marker format is:
//
//	__JPIPE_END_<exit_code>_<token>__
//
// Token is 16 hex chars (64 bits) so collision with real command output is
// astronomically unlikely.
type Sentinel struct {
	token string
	re    *regexp.Regexp
}

// NewSentinel creates a Sentinel with a fresh random token.
func NewSentinel() *Sentinel {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("jpipe: crypto/rand failed: " + err.Error())
	}
	tok := hex.EncodeToString(raw[:]) // 16 hex chars
	return newSentinelWithToken(tok)
}

func newSentinelWithToken(tok string) *Sentinel {
	// (?m) so ^ / $ work per-line. We anchor to literal characters so
	// regex injection is impossible.
	pat := regexp.MustCompile(`__JPIPE_END_(\d+)_` + regexp.QuoteMeta(tok) + `__`)
	return &Sentinel{token: tok, re: pat}
}

// Token returns the random token for this sentinel.
func (s *Sentinel) Token() string { return s.token }

// WrapCommand returns the shell snippet that runs cmd and prints the marker
// after, including the exit status. A trailing newline triggers execution.
func (s *Sentinel) WrapCommand(cmd string) string {
	// The leading newline before the marker makes the marker its own line
	// regardless of whether cmd's output ends with a newline.
	return fmt.Sprintf("%s; printf '\\n__JPIPE_END_%%d_%s__\\n' $?\n", cmd, s.token)
}

// ParseOutput inspects raw bytes captured from the PTY since the command
// was sent. Returns (stdout, exitCode, done, err).
//   - done=false: marker not yet seen, caller should keep reading
//   - done=true: marker found, stdout is the bytes between the command echo
//     and the marker, exitCode is the integer the marker carried
//
// stripCmdEcho: when true, strips the first line if it looks like a command
// echo. PTY-attached shells echo the typed command back; we don't want that
// in the returned stdout. Pass true on the first parse call for an exec.
func (s *Sentinel) ParseOutput(raw []byte, stripCmdEcho bool) (stdout string, exitCode int, done bool, err error) {
	loc := s.re.FindSubmatchIndex(raw)
	if loc == nil {
		return "", 0, false, nil
	}

	// Bytes before the marker = command echo + actual output
	pre := raw[:loc[0]]
	// loc[2]:loc[3] is the exit code submatch
	code, errParse := strconv.Atoi(string(raw[loc[2]:loc[3]]))
	if errParse != nil {
		return "", 0, false, fmt.Errorf("sentinel: parse exit code: %w", errParse)
	}

	body := string(pre)
	if stripCmdEcho {
		// PTY typically echoes the wrapped command on the first line. Drop it.
		// The wrapped command itself contains the sentinel format, so the echo
		// will too — find the first newline after the first sentinel
		// occurrence in the echo and treat everything after as output.
		if i := strings.Index(body, "\n"); i >= 0 {
			body = body[i+1:]
		}
	}
	// Trim trailing newline that's left by the leading "\n" in the marker.
	body = strings.TrimRight(body, "\r\n")
	return body, code, true, nil
}

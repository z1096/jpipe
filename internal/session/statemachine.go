package session

// State is the lifecycle state of a Session.
type State int

const (
	StateInit State = iota
	StateAtMenu
	StateReady
	StateExecuting
	StateDead
)

func (s State) String() string {
	switch s {
	case StateInit:
		return "init"
	case StateAtMenu:
		return "at_menu"
	case StateReady:
		return "ready"
	case StateExecuting:
		return "executing"
	case StateDead:
		return "dead"
	}
	return "unknown"
}

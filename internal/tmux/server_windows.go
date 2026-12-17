//go:build windows

package tmux

// psmux has no socket to lose and no SIGUSR1; nothing to remember or heal.
func (h *ExecHost) remember()                       {}
func (h *ExecHost) reconnect() (healed, alive bool) { return false, false }

// WindowOrigin is not available on psmux.
func (h *ExecHost) WindowOrigin(string) (Origin, bool) { return Origin{}, false }

func (h *ExecHost) ourServerElsewhere() bool { return false }

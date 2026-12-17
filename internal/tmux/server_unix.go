//go:build !windows

package tmux

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// signalServer asks a tmux server to recreate its socket. tmux documents
// SIGUSR1 for exactly this: "If the socket is accidentally removed, the
// SIGUSR1 signal may be sent to the tmux server process to recreate it."
// A variable so tests can make the heal fail.
var signalServer = func(pid int) error { return syscall.Kill(pid, syscall.SIGUSR1) }

// procState is what identify could tell about a pid.
type procState int

const (
	procGone    procState = iota // no such process
	procOther                    // a process, but not our tmux
	procTmux                     // a tmux process
	procUnknown                  // could not tell (ps failed): never "gone"
)

// identify reports a process's start time (UTC, so a timezone change between
// runs cannot make our server look like another process) and what it is.
// A failure to ask is procUnknown, not procGone: under the memory pressure of
// the 2026-12-16 incident, a failed fork must not read as "server gone",
// which would prune every window and start a second server on the path.
// A variable so tests can make ps fail.
var identify = func(pid int) (string, procState) {
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return "", procGone
	} else if errors.Is(err, syscall.EPERM) {
		return "", procOther // another user's process cannot be our server
	}
	cmd := exec.Command("ps", "-o", "lstart=", "-o", "comm=", "-p", strconv.Itoa(pid))
	cmd.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")
	out, err := cmd.Output()
	s := strings.TrimRight(string(out), "\n ")
	if err != nil || len(s) < 25 {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return "", procGone // exited while we asked
		}
		return "", procUnknown
	}
	// lstart is fixed-width ("Sun Nov 29 09:08:54 2026"); comm follows.
	start := strings.TrimSpace(s[:24])
	if filepath.Base(strings.TrimSpace(s[24:])) == "tmux" {
		return start, procTmux
	}
	return start, procOther
}

// ours reports whether the remembered server is still running: yes, no, or —
// when ps cannot say — "assume yes", which never prunes and never signals.
func ours(ref ServerRef) (alive, sure bool) {
	start, st := identify(ref.PID)
	switch st {
	case procTmux:
		return start == ref.Start, true
	case procUnknown:
		return true, false
	default:
		return false, true
	}
}

// ourServerElsewhere is checked when a server answers but has no Commander
// session: if that server is not the one we remember, and ours still runs,
// ours lost the socket path to a newcomer — our windows are not gone.
func (h *ExecHost) ourServerElsewhere() bool {
	ref, ok := h.known()
	if !ok || answeringPid() == ref.PID {
		return false
	}
	alive, _ := ours(ref)
	return alive
}

// answeringPid is the pid of the server answering on the socket, or 0.
func answeringPid() int {
	out, err := tmuxCmd("display-message", "-p", "#{pid}").Output()
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return pid
}

// remember re-identifies the reachable server, at most every rememberEvery.
func (h *ExecHost) remember() {
	h.srvMu.Lock()
	due := time.Since(h.srvChecked) >= rememberEvery
	if due {
		h.srvChecked = time.Now()
	}
	h.srvMu.Unlock()
	if !due {
		return
	}
	out, err := tmuxCmd("display-message", "-p", "#{pid}\t#{socket_path}").Output()
	if err != nil {
		return
	}
	p, sock, _ := strings.Cut(strings.TrimSpace(string(out)), "\t")
	pid, _ := strconv.Atoi(p)
	if pid <= 0 {
		return
	}
	if start, st := identify(pid); st == procTmux {
		h.store(ServerRef{PID: pid, Start: start, Socket: sock})
	}
}

// reconnect runs when tmux finds no server. healed: our server answers again.
// alive: our server is still running, so "no windows" would be a lie.
func (h *ExecHost) reconnect() (healed, alive bool) {
	h.healMu.Lock()
	defer h.healMu.Unlock()
	ref, ok := h.known()
	if !ok {
		return false, false
	}
	alive, sure := ours(ref)
	if !alive {
		return false, false // gone, or the pid now belongs to something else
	}
	if !sure {
		return false, true // cannot tell: never signal, never call it gone
	}
	switch p := answeringPid(); {
	case p == ref.PID:
		return true, true // another caller already healed it
	case p != 0:
		// Another server holds the path. SIGUSR1 would make ours take it
		// back (tmux unlinks before binding) and strand the newcomer.
		log.Printf("tmux: server %d lost %s to server %d; not taking it back", ref.PID, ref.Socket, p)
		return false, true
	}
	if err := signalServer(ref.PID); err != nil {
		log.Printf("tmux: server %d unreachable at %s; SIGUSR1 failed: %v", ref.PID, ref.Socket, err)
		return false, true
	}
	for i := 0; i < 40; i++ {
		if answeringPid() == ref.PID {
			log.Printf("tmux: socket %s for server %d was missing; recreated it", ref.Socket, ref.PID)
			return true, true
		}
		time.Sleep(50 * time.Millisecond)
	}
	log.Printf("tmux: server %d unreachable at %s after SIGUSR1", ref.PID, ref.Socket)
	return false, true
}

// WindowOrigin reads a window's launch facts from its pane process.
// ok is false when the window or its process cannot be read, or says nothing
// Commander launched it with.
func (h *ExecHost) WindowOrigin(windowID string) (Origin, bool) {
	out, err := tmuxCmd("display-message", "-p", "-t", windowID, "#{pane_pid}\t#{pane_start_command}").Output()
	if err != nil {
		return Origin{}, false
	}
	p, start, _ := strings.Cut(strings.TrimRight(string(out), "\n"), "\t")
	pid, _ := strconv.Atoi(p)
	if pid <= 0 {
		return Origin{}, false
	}
	env, err := exec.Command("ps", "eww", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return Origin{}, false
	}
	o := parseOrigin(start, string(env))
	return o, o.SessionID != "" || o.Tag != ""
}

package main

// The LiteLLM proxy's identity — its master key and port — can outlive a
// Commander restart. Sessions keep running in tmux across a quit, and their
// environment carries ANTHROPIC_BASE_URL (the port) and ANTHROPIC_AUTH_TOKEN
// (the key); a fresh key or port would leave them talking to nothing. The key
// lives in the keychain, never in a file; the port in the state dir.
//
// While Commander is closed those sessions send the key to a port nobody
// owns. So the key is reused only when it is needed — routed sessions
// survived and the old port is still free — and replaced otherwise; a key a
// squatter captured dies at the next start.

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/router"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
	"github.com/zalando/go-keyring"
)

// proxyKeyRef is the keychain entry holding the proxy's master key.
const proxyKeyRef = "COMMANDER_PROXY_KEY"

// stateDir is Commander's runtime state directory (COMMANDER_STATE_DIR in
// tests).
func (a *App) stateDir() string {
	if d := os.Getenv("COMMANDER_STATE_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "commander")
}

func (a *App) proxyPortPath() string { return filepath.Join(a.stateDir(), "proxy-port") }

// loadProxyIdentity returns the proxy's master key (created and stored once)
// and the last port if it is free now, else 0 (pick a new one).
func (a *App) loadProxyIdentity() (key string, port int) {
	key, err := secrets.Get(proxyKeyRef)
	switch {
	case err == nil && key != "":
	case err == nil || errors.Is(err, keyring.ErrNotFound):
		key = randomHex(24)
		storeProxyKey(key)
	default:
		// The keychain is unavailable right now (locked, refused): a per-run
		// key, and the stored one is left alone for the sessions holding it.
		return randomHex(24), 0
	}
	b, err := os.ReadFile(a.proxyPortPath())
	if err != nil {
		return key, 0
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || p <= 0 || p > 65535 {
		return key, 0
	}
	// Busy: only if Commander just reaped its own orphaned proxy is it worth
	// waiting for the port to free. Anyone else holding it is a stranger, and
	// the identity is dropped at once.
	if !portFree(p) && !a.reapedProxy {
		return key, 0
	}
	deadline := time.Now().Add(portWait)
	for {
		if portFree(p) {
			return key, p
		}
		if time.Now().After(deadline) {
			return key, 0 // taken by something else: surviving sessions lose it either way
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// portWait is how long loadProxyIdentity waits for a reaped proxy's port.
var portWait = 3 * time.Second

// portFree reports whether p is free on every loopback address sessions may
// reach: they connect to "localhost", which can resolve to ::1 as well as
// 127.0.0.1. A machine without IPv6 loopback is checked on IPv4 alone.
func portFree(p int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
	if err != nil {
		return false
	}
	ln.Close()
	ln6, err := net.Listen("tcp", fmt.Sprintf("[::1]:%d", p))
	if err != nil {
		return !errors.Is(err, syscall.EADDRINUSE)
	}
	ln6.Close()
	return true
}

// storeProxyKey saves the key; if the keychain refuses, the stale entry is
// removed so a later start can't hand sessions an old key (review #5).
func storeProxyKey(key string) {
	if err := secrets.Set(proxyKeyRef, key); err != nil {
		_ = secrets.Delete(proxyKeyRef)
	}
}

// saveProxyPort records the port the proxy came up on.
func (a *App) saveProxyPort(port int) {
	if port <= 0 {
		return
	}
	p := a.proxyPortPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	tmp := p + ".tmp"
	if os.WriteFile(tmp, []byte(strconv.Itoa(port)), 0o600) == nil {
		_ = os.Rename(tmp, p)
	}
}

// initProxyIdentity sets up the proxy controller with the stored key and the
// last port (when free). resumeRoutedSessions decides whether they stand.
func (a *App) initProxyIdentity() {
	key, port := a.loadProxyIdentity()
	a.masterKey = key
	a.router = router.NewController(port)
	a.proxyReused = port != 0
}

// rotateProxyKey replaces the master key (stored for the next restart) and
// lets the proxy pick a fresh port.
func (a *App) rotateProxyKey() {
	a.masterKey = randomHex(24)
	storeProxyKey(a.masterKey)
	if a.router != nil {
		a.router.Port = 0
	}
	a.proxyReused = false
}

// resumeRoutedSessions keeps the old key and port only for routed sessions
// that survived a restart, and starts the proxy for them in the background
// so their next message has somewhere to go. Otherwise the key is replaced
// and nothing starts.
func (a *App) resumeRoutedSessions() {
	a.mu.Lock()
	routed := false
	for _, s := range a.sessions {
		if s.Provider != "" && s.Provider != config.ProviderAnthropic {
			routed = true
			break
		}
	}
	a.mu.Unlock()
	a.routerMu.Lock() // the key and port are read by launches from here on
	reuse := routed && a.proxyReused
	if !reuse {
		// No one needs the old identity, or its port is taken (the surviving
		// sessions can't be reached there anyway): new key, new port.
		a.rotateProxyKey()
	}
	a.routerMu.Unlock()
	if !reuse {
		if routed {
			a.reportError("Sessions from before the restart can't reach the model proxy (its port is in use by something else). Relaunch them to continue.")
		}
		return
	}
	up := a.routerUp
	if up == nil {
		up = a.ensureRouter
	}
	go func() {
		if err := up(); err != nil {
			a.reportError("Couldn't restart the model proxy for running sessions: " + err.Error())
		}
	}()
}

// dropReusedIdentity is called (under routerMu) when the proxy failed to
// start on the previous run's port. The key is replaced unless the failure is
// positively benign: benign means litellm never launched (nothing could have
// bound the port), and a quit stopping the start is benign too. Anything
// else — including a stranger on the port — rotates.
func (a *App) dropReusedIdentity(benign bool) {
	if !a.proxyReused || benign || a.shuttingDown.Load() {
		return
	}
	a.rotateProxyKey()
	a.reportError("The model proxy couldn't start on its previous port; sessions from before the restart need relaunching.")
}

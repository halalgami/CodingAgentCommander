package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/halalgami/CodingAgentCommander/internal/attach"
	"github.com/halalgami/CodingAgentCommander/internal/autocont"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/deps"
	"github.com/halalgami/CodingAgentCommander/internal/hookmgr"
	"github.com/halalgami/CodingAgentCommander/internal/launch"
	"github.com/halalgami/CodingAgentCommander/internal/ledger/live"
	"github.com/halalgami/CodingAgentCommander/internal/pricing"
	"github.com/halalgami/CodingAgentCommander/internal/ptybridge"
	"github.com/halalgami/CodingAgentCommander/internal/quota"
	"github.com/halalgami/CodingAgentCommander/internal/router"
	"github.com/halalgami/CodingAgentCommander/internal/sidebar"
	"github.com/halalgami/CodingAgentCommander/internal/tmux"
	"github.com/halalgami/CodingAgentCommander/internal/transcripts"
	"github.com/halalgami/CodingAgentCommander/internal/winstate"
	"github.com/halalgami/CodingAgentCommander/internal/wsterm"
)

// BuildInfo is the app version/build stamp shown in the About panel. Values are
// injected at build time via ldflags (see Makefile); defaults are dev-run values.
type BuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"buildDate"`
}

// GetBuildInfo returns the ldflags-injected version stamp (main.appVersion etc.).
func (a *App) GetBuildInfo() BuildInfo {
	return BuildInfo{Version: appVersion, Commit: appCommit, BuildDate: appBuildDate}
}

// App is the Wails backend.
type App struct {
	ctx        context.Context
	cfg        config.Config
	host       tmux.Host
	wsPort     int
	wsListener net.Listener
	mu         sync.Mutex
	// current holds the session the single pane is showing.
	current string
	// sessions is the in-memory registry of launched sessions, keyed by
	// tmux window id. Guarded by mu.
	sessions map[string]*sessionRec
	// ledger owns the live session tracker, transcript ingest and (after
	// opt-in) the persistent project history.
	ledger   *ledgerSvc
	notifier Notifier
	emitter  Emitter
	quota    *quota.Sampler
	// masterKey is a random per-run secret used to authenticate to the local
	// LiteLLM proxy.
	masterKey string
	// wsToken is a random per-run secret gating the /ws terminal stream and the
	// /notify hook endpoint against other local processes / browser pages.
	wsToken string
	// configPath is where a.cfg was loaded from, and where mutations
	// (AddModel/RemoveModel) are persisted back to.
	configPath string
	// windows remembers each tmux window's model and Remote Control flag. This
	// was a pair of tmux user options until psmux turned out not to scope them
	// per window — see internal/winstate. Never nil: NewApp gives it a
	// memory-only store so a not-yet-started App is still usable.
	windows        *winstate.Store
	sidebar        *sidebar.Store
	stats          statsState                 // Al Asturlab (stats_bindings.go)
	ai             aiState                    // Al Asturlab AI features (asturlab_ai_bindings.go)
	dh             docHelperState             // documents library helper (dochelper_bindings.go)
	roomsSvc       roomsState                 // Commander rooms (rooms_bindings.go)
	roomStatus     atomic.Pointer[statusPump] // automatic room status (rooms_status.go)
	roomAgents     atomic.Pointer[roomAgents] // room MCP tools, inserts, listening (rooms_agent.go)
	roomsListenIPs []string                   // tests: 127.0.0.1
	roomsQueued    func() int                 // tests
	quitAnyway     atomic.Bool
	// autocont counts auto-continue nudges per Claude session; hookHTTP is
	// whether the installed Claude Code takes the http Stop hook (≥ 2.1.210).
	autocont *autocont.Tracker
	hookHTTP atomic.Bool

	// errors reported during startup wait for the frontend (TakeStartupErrors)
	errMu       sync.Mutex
	holdingErrs bool
	errsTaken   bool
	heldErrs    []string
	// router is the lazily-started local LiteLLM proxy used for routed
	// (non-anthropic) models. Guarded by routerMu.
	router   *router.Controller
	routerMu sync.Mutex
	// routerHash fingerprints the resolved config (yaml+env) the running proxy
	// was started with, so ensureRouter can detect drift (a model or key added
	// after start) and restart instead of serving a stale model list.
	routerHash string
	// routerUp brings the router up for a routed launch (ensureRouter outside
	// tests, which stub it so no LiteLLM process starts).
	routerUp func() error
	// probe is the pre-launch check for a routed model (preflight.go);
	// preflightOK holds when each model last passed it. Guarded by mu.
	probe       func(ctx context.Context, modelID string) router.ProbeResult
	preflightOK map[string]time.Time
	// runtimeInstalling guards against overlapping first-run LiteLLM installs
	// (a double-clicked Install button); a second call no-ops while one runs.
	runtimeInstalling atomic.Bool
	// discovering guards the Anthropic model-discovery pass. Only the drawer's
	// refresh button starts one now, but a double click must not merge twice
	// concurrently (that would race on a.cfg between read and persist).
	discovering atomic.Bool
	// pwshInstalling does the same for the on-demand PowerShell 7 download,
	// which matters more there: the archive is ~106 MB, so a double click would
	// otherwise mean downloading it twice into the same staging directory.
	pwshInstalling atomic.Bool
	// statCache memoizes parsed transcript stats keyed by path, invalidated by
	// mtime, so the 5s stats poll doesn't re-parse unchanged transcripts.
	statCache map[string]statEntry
	statMu    sync.Mutex
	// testCompanion, when non-nil, short-circuits companionSnapshot with a
	// fixed value so unit tests don't depend on live session/tmux state.
	testCompanion *CompanionState
	// finishSeq increments once per session finish (handleNotify); lastFinished
	// is that session's Name. Both feed companionState so the overlay can name
	// the just-finished session in a speech bubble. Guarded by mu.
	finishSeq    int
	lastFinished string
	// companion is the persisted desktop-companion configuration (enabled,
	// size, opacity, jiggle, model path). Guarded by companionMu.
	companion   CompanionConfig
	companionMu sync.Mutex
	// packPaths maps a media id to the absolute file path it serves, rebuilt
	// on every pack load. The media handler resolves ONLY through this map, so
	// a request path can never reach the filesystem. Guarded by packMu.
	packPaths map[string]string
	packMu    sync.Mutex
	// packGenPreviews is the same kind of map for a pack still being generated,
	// so the wizard can show art before it is saved. Kept separate from
	// packPaths, not merged into it, because LoadCompanionPack REPLACES
	// packPaths wholesale — merging would make previews vanish the moment
	// anything reloaded the live pack. Guarded by packMu, since both maps feed
	// the same handler.
	packGenPreviews map[string]string
	// packLibrary is the id map for THUMBNAILS of packs the user is browsing
	// but has not selected. Separate again, and for the same reason: packPaths
	// is replaced wholesale on every load, so the library's pictures would
	// vanish the moment any pack was chosen. Guarded by packMu.
	packLibrary map[string]string
	// loopPreviews serves the loop editor's current preview (one id at a
	// time). Separate for the same reason as packGenPreviews. Guarded by packMu.
	loopPreviews map[string]string
	// loopEdit is the loop editor's session, nil when it is closed. Guarded
	// by loopMu.
	loopEdit *loopEditSession
	loopMu   sync.Mutex
	// raidPaths maps a /media/raid/ id to the real file path it serves; rebuilt
	// on every raid pack load. raidDir is the active raid pack ("" = bundled).
	// Guarded by raidMu.
	raidPaths map[string]string
	raidDir   string
	raidMu    sync.Mutex
	// raidOpMu serialises whole raid pack operations (ensure → store → view):
	// Wails runs each bound call on its own goroutine (heroine packs review #4).
	raidOpMu sync.Mutex
	// attachMedia maps a confirmation thumbnail id to the symlink-resolved
	// image path it serves (/media/attach/<id>). Same shape and guarantees as
	// packPaths; ids are hashes, never paths. attachStore is the
	// pasted/captured-file folder, created lazily by attachments().
	attachMu    sync.Mutex
	attachMedia map[string]string
	attachStore *attach.Store
	// packGen is the single in-flight-or-unsaved generation run, and packGenMu
	// is the claim on that slot. A run holds the slot until its art is saved or
	// explicitly discarded: everything in a staging folder was paid for, so a
	// new run waits rather than clearing it. See packgen_run.go.
	packGen   *packGenRun
	packGenMu sync.Mutex
	// historyMu guards projects.json reads/writes (project-open history).
	historyMu sync.Mutex
	// freshInstall is true for the whole process's life iff config.toml did
	// not exist when startup() ran — see detectFreshInstall. Set once, before
	// any concurrent reader can exist, and read thereafter under mu inside
	// companionSnapshot alongside finishSeq/lastFinished.
	freshInstall bool
}

// Emitter emits a frontend event.
type Emitter interface {
	Emit(event string, data ...any)
}

type wailsEmitter struct{ a *App }

func (w wailsEmitter) Emit(event string, data ...any) {
	if w.a.ctx != nil {
		wruntime.EventsEmit(w.a.ctx, event, data...)
	}
}

// now is a tiny seam so tests don't depend on wall clock.
func (a *App) now() time.Time { return time.Now() }

// projectsRoot is ~/.claude/projects (overridable in tests).
func (a *App) projectsRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

// NewApp constructs the backend.
func NewApp() *App {
	a := &App{host: tmux.NewExecHost(), sessions: map[string]*sessionRec{}, notifier: nativeNotifier{}, autocont: autocont.NewTracker(),
		windows: winstate.Open(""), sidebar: sidebar.Open("")}
	a.emitter = wailsEmitter{a: a}
	a.ledger = newLedgerSvc(a)
	a.raidDir = readRaidConfig()
	a.routerUp = a.ensureRouter
	a.probe = a.defaultProbe
	a.preflightOK = map[string]time.Time{}
	return a
}

// settingsPath is ~/.claude/settings.json, where Claude Code hooks live.
func (a *App) settingsPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json")
}

func configPath() string {
	if p := os.Getenv("COMMANDER_CONFIG"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "commander", "config.toml")
}

// detectFreshInstall reports whether path did not exist at the moment of the
// call — the signal for "this is the very first run". It must be checked
// BEFORE loadConfigFrom, which creates a default config.toml as a side
// effect of the file being missing (see loadConfigFrom's doc comment); calling
// it after would always observe the file loadConfigFrom just wrote and report
// false. A pure path->bool function so the "once, then never again for this
// path" property is unit-testable without going through startup()'s network
// and tmux side effects.
func detectFreshInstall(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

// loadConfigFrom loads the catalog. A missing file is first-run, not an
// error: Commander seeds the native-Anthropic starter catalog and writes it,
// so a fresh install boots launchable with zero setup (subscription users
// need no keys). Any other load error (bad TOML, empty catalog) still fails.
func (a *App) loadConfigFrom(path string) error {
	c, err := config.Load(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		c = config.Default()
		if serr := config.Save(path, c); serr != nil {
			return serr
		}
	}
	a.cfg = c
	a.configPath = path
	return nil
}

// reportError surfaces a non-fatal failure to the user as a toast.
//
// Commander is a GUI binary with no console attached, so log output goes
// nowhere anyone will read: a catalog merge that failed to persist looked
// exactly like one that worked, and the picker just stayed stale. Emitting
// means the one person who can act on it finds out.
//
// Safe before startup and in tests, where there is no context to emit on:
// wailsEmitter.Emit is already nil-ctx guarded (app.go:169-173), and routing
// through the seam makes the failure paths assertable.
func (a *App) reportError(msg string) {
	a.errMu.Lock()
	if a.holdingErrs {
		a.heldErrs = append(a.heldErrs, msg)
		a.errMu.Unlock()
		return
	}
	a.errMu.Unlock()
	if a.emitter == nil {
		return
	}
	a.emitter.Emit("app:error", msg)
}

// holdStartupErrors keeps errors reported during startup (before the frontend
// listens, when an emitted toast would be lost) until TakeStartupErrors.
//
// A no-op once the frontend has taken them: on darwin OnStartup runs in a
// goroutine while the page loads, and a hold started after the take would
// never be released. A safety release after 20 s covers a frontend that never asks.
func (a *App) holdStartupErrors() {
	a.errMu.Lock()
	if !a.errsTaken {
		a.holdingErrs = true
	}
	a.errMu.Unlock()
	time.AfterFunc(20*time.Second, func() {
		for _, m := range a.TakeStartupErrors() {
			a.reportError(m)
		}
	})
}

// TakeStartupErrors returns the errors held since startup and lets later ones
// through as app:error events. The frontend calls it once it is listening.
func (a *App) TakeStartupErrors() []string {
	a.errMu.Lock()
	defer a.errMu.Unlock()
	out := a.heldErrs
	a.heldErrs, a.holdingErrs, a.errsTaken = nil, false, true
	if out == nil {
		out = []string{}
	}
	return out
}

// startup is the Wails OnStartup hook: load config and start the ws server.
func (a *App) startup(ctx context.Context) {
	a.holdStartupErrors()
	a.ctx = ctx
	// Finder/Dock launches inherit launchd's minimal PATH; make homebrew,
	// pip-user, and /etc/paths.d locations visible so tmux/claude/litellm
	// resolve the same as from a terminal.
	launch.AugmentPATH()
	// After AugmentPATH so a Finder launch finds tmux. Off the startup path:
	// a wedged tmux must not delay the window.
	go logLaunch()
	// Must run before loadConfigFrom, which creates config.toml when absent.
	a.mu.Lock()
	a.freshInstall = detectFreshInstall(configPath())
	a.mu.Unlock()
	if err := a.loadConfigFrom(configPath()); err != nil {
		// Surface via an empty picker; the UI shows a config hint.
		return
	}
	a.refreshAnthropicModels()
	// No live discovery here or on a timer (owner, 2026-11-15: no unnecessary
	// calls with the Claude login). Anthropic is asked for new models only when
	// the user presses Refresh in the Models drawer (RefreshModels); the
	// built-in catalog above covers every model known at build time.
	a.masterKey = randomHex(24)
	a.wsToken = randomHex(24)
	// Reap any litellm orphaned by a prior unclean exit before starting fresh.
	router.ReapStale(a.litellmConfigPath())
	a.router = router.NewController(0)
	a.startWS()
	// Pasted/captured attachments older than a week are this app's to delete;
	// dropped files were never copied and are untouched.
	go func() { _, _ = a.attachments().Reap(7 * 24 * time.Hour) }()
	a.setHookHTTP(autocont.HookReady(deps.ClaudeVersion()))
	if err := hookmgr.Install(a.settingsPath(), a.wsPort, a.wsToken, a.hookHTTP.Load()); err != nil {
		// The toast is likely lost: startup runs before the frontend subscribes.
		log.Printf("hookmgr: %v", err)
		var se *hookmgr.SkippedError
		if errors.As(err, &se) {
			a.reportError(fmt.Sprintf("Couldn't install Commander's Claude Code hooks for: %s — ~/.claude/settings.json has an unexpected shape there", strings.Join(se.Events, ", ")))
		} else {
			a.reportError(fmt.Sprintf("Couldn't install Commander's Claude Code hooks: %v", err))
		}
	}
	a.ledger.start(a.ctx)
	a.startQuota(a.ctx)
	if err := a.openRooms(); err != nil {
		a.reportError("Rooms could not start: " + err.Error())
	}
	a.windows = winstate.Open(a.winStatePath())
	a.sidebar = sidebar.Open(a.sidebarPath())
	a.reconcile(a.reconcileWindows()) // adopt any windows surviving from a prior run
	a.initCompanion()                 // load config, reconcile the overlay with its kind, push state
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// winStatePath is where per-window state (model, Remote Control) is persisted.
func (a *App) winStatePath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "commander", "windows.json")
}

// GetCompanionConfig returns the current companion configuration for the
// frontend's settings panel.
func (a *App) GetCompanionConfig() CompanionConfig {
	a.companionMu.Lock()
	defer a.companionMu.Unlock()
	return a.companion
}

// saveAndSyncCompanion mutates the in-memory companion config under lock,
// clamps it, and persists it to disk.
func (a *App) saveAndSyncCompanion(mut func(*CompanionConfig)) error {
	a.companionMu.Lock()
	mut(&a.companion)
	a.companion = a.companion.clamped()
	c := a.companion
	a.companionMu.Unlock()
	return saveCompanionConfig(c)
}

// mediaHandler is the asset server's fallback handler: wails calls it for any
// GET the embedded assets answer with os.ErrNotExist. It serves user-supplied
// media files from disk, addressed by ids this process registered itself —
// never by a path taken from the request.
//
// Unexported deliberately: main.go is in this package and can call it, while
// an exported method would be bound into TypeScript and force the generator to
// render http.Handler.
func (a *App) mediaHandler() http.Handler { return a.packMediaHandler() }

func (a *App) startWS() {
	ln, err := stableListen(filepath.Join(filepath.Dir(configPath()), "listen-port"))
	if err != nil {
		return
	}
	a.wsPort = ln.Addr().(*net.TCPAddr).Port
	a.wsListener = ln
	mux := http.NewServeMux()
	overlayRoutesFn(a, mux)
	mux.HandleFunc("/ws", wsterm.Handler(a.wsToken, func() (*ptybridge.Bridge, error) {
		a.mu.Lock()
		cur := a.current
		a.mu.Unlock()
		if cur == "" {
			return nil, fmt.Errorf("no session selected")
		}
		b, err := ptybridge.Attach(a.cfg.TmuxSession, 50, 200)
		if err != nil {
			return nil, err
		}
		if cur != "" {
			_ = b.SelectWindow(cur)
		}
		return b, nil
	}))
	mux.HandleFunc("/notify", func(w http.ResponseWriter, r *http.Request) {
		if a.wsToken != "" && subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("token")), []byte(a.wsToken)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		a.handleNotify(body)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/stop", a.stopHandler())
	mux.HandleFunc("/mcp", a.mcpHandler()) // room tools, bearer token per session (rooms spec §10.1)
	go func() { _ = http.Serve(ln, mux) }()
}

// WSPort returns the local websocket port for the terminal stream.
func (a *App) WSPort() int { return a.wsPort }

// WSToken returns the per-run token the frontend must present on the /ws stream.
func (a *App) WSToken() string { return a.wsToken }

// SessionStats returns the card data for a session.
func (a *App) SessionStats(windowID string) SessionStats {
	a.mu.Lock()
	r := a.sessions[windowID]
	if r == nil {
		a.mu.Unlock()
		return SessionStats{}
	}
	model, provider, status := r.Model, r.Provider, r.Status
	cwd, tpath, launched := r.Cwd, r.TranscriptPath, r.LaunchedAt
	sid := r.ClaudeSessionID
	remoteControl := r.RemoteControl
	a.mu.Unlock()

	st := SessionStats{
		Model: model, Provider: provider, Status: status,
		UptimeSeconds: int(a.now().Sub(launched).Seconds()),
		RemoteControl: remoteControl,
		Cwd:           cwd,
	}
	st.SessionID = sid
	if sid != "" {
		st.AutoContinues = a.autocont.Count(sid)
	}
	if g := a.ra(); g != nil {
		st.Listening = g.listening(windowID)
	}
	var ls live.Session
	ok := false
	if sid != "" {
		ls, ok = a.ledger.tracker.Get(sid)
	}
	if ok {
		st.Title, st.Activity, st.Tool, st.Target = ls.Title, string(ls.State), ls.Tool, ls.Target
		st.Summary, st.ActivitySince, st.Unread = ls.Summary, ls.SinceMs, ls.Unread
		st.ContextTokens, st.Turns = int(ls.ContextTokens), int(ls.Messages)
		st.Hotspot = ls.State == live.Tool && a.ledger.isHotspot(cwd, ls.TargetPath)
	} else {
		if tpath == "" {
			if p, err := transcripts.NewestTranscript(a.projectsRoot(), cwd); err == nil {
				tpath = p
			}
		}
		if tpath != "" {
			st.ContextTokens, st.Turns = a.transcriptStats(tpath)
		}
	}
	if m, ok := a.modelByID(model); ok {
		// Every session bands by context fullness now. The dollar band it
		// replaced only ever applied to models carrying a rate, which in
		// practice meant the hand-written native Anthropic table — sessions
		// billed by subscription, where a per-turn figure was invented and
		// cost-red was noise.
		st.ContextWindow = m.ContextWindow()
		st.Band = pricing.ContextBand(st.ContextTokens, st.ContextWindow)
	}
	return st
}

// PickFolder opens a native directory picker and returns the chosen absolute
// path, or "" if the user cancels.
func (a *App) PickFolder() (string, error) {
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "Choose project folder",
	})
}

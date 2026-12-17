package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// local-models.log: one line per step of an install, check, remove or start,
// so a failure nobody saw on screen can still be read afterwards. It holds
// model names and Ollama addresses only, never keys or prompts.
const localLogMax = 512 << 10

var localLogMu sync.Mutex

// LocalResultView is the last install, check or remove and how it ended,
// kept so Capabilities → Models on this Mac can show a failure after its window
// closed.
type LocalResultView struct {
	Kind    string `json:"kind"` // install | check | remove
	Model   string `json:"model"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	At      int64  `json:"at"` // unix seconds; 0 = nothing yet
}

func (a *App) localLog(format string, args ...any) {
	localLogMu.Lock()
	defer localLogMu.Unlock()
	dir := a.stateDir()
	_ = os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, "local-models.log")
	if fi, err := os.Stat(p); err == nil && fi.Size() >= localLogMax {
		_ = os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	// One line per entry: text from a server (an Ollama error) can't forge
	// further lines.
	line := strings.NewReplacer("\r", " ", "\n", " ").Replace(fmt.Sprintf(format, args...))
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), line)
}

// localResult logs how an operation ended and keeps it as the last result.
func (a *App) localResult(kind, model string, err error, okMsg string) {
	v := LocalResultView{Kind: kind, Model: model, OK: err == nil, Message: okMsg, At: time.Now().Unix()}
	label := model
	if label == "" {
		label = "(unknown model)"
	}
	if err != nil {
		v.Message = err.Error()
		a.localLog("%s %s: FAILED: %s", kind, label, v.Message)
	} else {
		a.localLog("%s %s: %s", kind, label, okMsg)
	}
	a.lo.mu.Lock()
	a.lo.last = v
	a.lo.mu.Unlock()
}

// LocalLastResult is the last install, check or remove since Commander started.
func (a *App) LocalLastResult() LocalResultView {
	a.lo.mu.Lock()
	defer a.lo.mu.Unlock()
	return a.lo.last
}

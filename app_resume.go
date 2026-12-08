package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/halalgami/CodingAgentCommander/internal/transcripts"
)

// Resume after a restart (owner, 2026-11-23): a reboot kills every tmux
// window, but Claude Code's transcripts survive in ~/.claude/projects. The
// launch box offers to resume a project's newest conversation, and to read
// it first.

// A session id names a file inside the project's transcript folder and is
// handed to claude as an argument, so it must not be a path or a flag.
var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,127}$`)

// chatPath resolves a session id to that folder's transcript, refusing ids
// that are not one.
func (a *App) chatPath(folder, id string) (string, error) {
	if !sessionIDRe.MatchString(id) {
		return "", fmt.Errorf("not a session id: %q", id)
	}
	p := a.ledger.transcriptPath(folder, id)
	if fi, err := os.Stat(p); err != nil || fi.IsDir() {
		return "", fmt.Errorf("no chat %s for %s", id, filepath.Base(folder))
	}
	return p, nil
}

// chatRunning reports whether a live window is writing conversation id: a
// second claude resumed on it would append to the same transcript.
func (a *App) chatRunning(folder, id string) bool {
	tp := a.ledger.transcriptPath(folder, id)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.sessions {
		if r != nil && (r.ClaudeSessionID == id || (r.TranscriptPath != "" && r.TranscriptPath == tp)) {
			return true
		}
	}
	return false
}

// LastChat describes the newest conversation for folder. No transcripts is not
// an error: the result's ID is empty and the box offers only a fresh start.
func (a *App) LastChat(folder string) (transcripts.ChatInfo, error) {
	p, err := transcripts.NewestTranscript(a.ledger.projectsRoot, folder)
	if err != nil {
		return transcripts.ChatInfo{}, nil
	}
	info, _, err := transcripts.ReadChat(p)
	if err != nil {
		return transcripts.ChatInfo{}, err
	}
	info.Running = a.chatRunning(folder, info.ID)
	return info, nil
}

// ChatLog returns the readable messages of one of folder's conversations.
func (a *App) ChatLog(folder, id string) ([]transcripts.ChatMsg, error) {
	p, err := a.chatPath(folder, id)
	if err != nil {
		return nil, err
	}
	_, msgs, err := transcripts.ReadChat(p)
	return msgs, err
}

// ResumeSession launches folder with claude --resume <id>, on any model (a
// model swap does the same). A routed model is probed first unless skipCheck,
// as LaunchSession does.
func (a *App) ResumeSession(folder, modelID, id string, remoteControl bool, profileID string, remember, skipCheck bool) (SessionInfo, error) {
	if _, err := a.chatPath(folder, id); err != nil {
		a.reportError(err.Error())
		return SessionInfo{}, err
	}
	if a.chatRunning(folder, id) {
		err := fmt.Errorf("that chat is still running in %s; switch to its window instead", filepath.Base(folder))
		a.reportError(err.Error())
		return SessionInfo{}, err
	}
	if profileID == "" {
		profileID = a.LaunchProfile(folder, true)
	}
	return a.launchWith(folder, modelID, remoteControl, skipCheck, []string{"--resume", id}, profileID, remember)
}

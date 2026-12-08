package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zalando/go-keyring"
)

func resumeApp(t *testing.T) (*App, *captureHost) {
	t.Helper()
	keyring.MockInit()
	a := NewApp()
	if err := a.loadConfigFrom("example.config.toml"); err != nil {
		t.Fatal(err)
	}
	ch := &captureHost{}
	a.host = ch
	a.sessions = map[string]*sessionRec{}
	a.ledger.projectsRoot = t.TempDir()
	return a, ch
}

func writeTranscript(t *testing.T, a *App, cwd, sid, body string) {
	t.Helper()
	p := a.ledger.transcriptPath(cwd, sid)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLastChatFindsTheNewestConversation(t *testing.T) {
	a, _ := resumeApp(t)
	cwd := t.TempDir()
	writeTranscript(t, a, cwd, "old", `{"type":"user","message":{"role":"user","content":"first"}}`+"\n")
	writeTranscript(t, a, cwd, "new", `{"type":"user","message":{"role":"user","content":"second"}}`+"\n")
	later := a.now().Add(60e9)
	os.Chtimes(a.ledger.transcriptPath(cwd, "new"), later, later)
	lc, err := a.LastChat(cwd)
	if err != nil {
		t.Fatal(err)
	}
	if lc.ID != "new" || lc.FirstPrompt != "second" {
		t.Errorf("LastChat = %+v", lc)
	}
}

func TestLastChatIsEmptyWithoutTranscripts(t *testing.T) {
	a, _ := resumeApp(t)
	lc, err := a.LastChat(t.TempDir())
	if err != nil || lc.ID != "" {
		t.Errorf("LastChat = %+v, %v", lc, err)
	}
}

func TestResumeSessionPassesResume(t *testing.T) {
	a, ch := resumeApp(t)
	cwd := t.TempDir()
	writeTranscript(t, a, cwd, "sid-9", "{}\n")
	if _, err := a.ResumeSession(cwd, "claude-sonnet-5", "sid-9", false, "", false, false); err != nil {
		t.Fatalf("ResumeSession: %v", err)
	}
	if len(ch.launched) != 1 {
		t.Fatalf("launched %d", len(ch.launched))
	}
	cmd := ch.launched[0].Command
	if len(cmd) != 3 || cmd[1] != "--resume" || cmd[2] != "sid-9" {
		t.Errorf("command = %v", cmd)
	}
}

func TestResumeSessionRejectsUnknownOrUnsafeIDs(t *testing.T) {
	a, ch := resumeApp(t)
	cwd := t.TempDir()
	writeTranscript(t, a, cwd, "sid-9", "{}\n")
	for _, id := range []string{"", "missing", "../sid-9", "sid-9/../sid-9", "-rf"} {
		if _, err := a.ResumeSession(cwd, "claude-sonnet-5", id, false, "", false, false); err == nil {
			t.Errorf("id %q accepted", id)
		}
	}
	if len(ch.launched) != 0 {
		t.Errorf("launched %d", len(ch.launched))
	}
}

func TestChatLogReadsOnlyThatFoldersTranscript(t *testing.T) {
	a, _ := resumeApp(t)
	cwd := t.TempDir()
	writeTranscript(t, a, cwd, "sid-9", `{"type":"user","message":{"role":"user","content":"hello"}}`+"\n")
	msgs, err := a.ChatLog(cwd, "sid-9")
	if err != nil || len(msgs) != 1 || msgs[0].Text != "hello" {
		t.Errorf("ChatLog = %v, %v", msgs, err)
	}
	if _, err := a.ChatLog(cwd, "../x"); err == nil {
		t.Error("unsafe id accepted")
	}
}

// Resuming the conversation a live window is still writing would start a
// second claude on the same session id and transcript (review, 2026-11-23).
func TestResumeRefusesAConversationThatIsStillRunning(t *testing.T) {
	a, ch := resumeApp(t)
	cwd := t.TempDir()
	writeTranscript(t, a, cwd, "live", "{}\n")
	a.sessions["@1"] = &sessionRec{Name: "p", Cwd: cwd, ClaudeSessionID: "live", Status: "active"}
	if _, err := a.ResumeSession(cwd, "claude-sonnet-5", "live", false, "", false, false); err == nil {
		t.Error("resumed a running conversation")
	}
	if len(ch.launched) != 0 {
		t.Errorf("launched %d", len(ch.launched))
	}
	lc, _ := a.LastChat(cwd)
	if !lc.Running {
		t.Errorf("LastChat does not say the chat is running: %+v", lc)
	}
}

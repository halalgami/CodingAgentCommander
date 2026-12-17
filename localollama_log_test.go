package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// waitLog waits for a line: install results are written from a goroutine.
func waitLog(t *testing.T, dir, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if strings.Contains(readLocalLog(t, dir), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("log lacks %q:\n%s", want, readLocalLog(t, dir))
}

func readLocalLog(t *testing.T, dir string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "local-models.log"))
	return string(b)
}

// Every install leaves a trail on disk: an install failure used to reach only
// the open window, so a failure nobody saw left nothing to read.
func TestInstallWritesLocalLog(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDER_STATE_DIR", dir)
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	a.InstallLocalModel(cs[0].Token, 2048)
	if ev, d := em.wait(t, "local-model:"); ev != "local-model:done" {
		t.Fatalf("install ended with %s %v", ev, d)
	}
	log := readLocalLog(t, dir)
	for _, want := range []string{
		"install moondream:latest: clicked (context 2048)",
		"install moondream:latest: downloading from http://127.0.0.1:",
		"install moondream:latest: downloaded; added local-moondream:latest",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	if v := a.LocalLastResult(); v.Kind != "install" || v.Model != "moondream:latest" || !v.OK || v.At == 0 {
		t.Errorf("last = %+v", v)
	}
}

func TestInstallFailuresAreLoggedAndKept(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDER_STATE_DIR", dir)
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	a.lo.diskFree = func(string) int64 { return 1 << 30 }
	a.InstallLocalModel(cs[0].Token, 2048)
	em.wait(t, "local-model:")
	waitLog(t, dir, "install moondream:latest: FAILED: not enough disk space")
	if v := a.LocalLastResult(); v.OK || v.Kind != "install" || !strings.Contains(v.Message, "disk") {
		t.Errorf("last = %+v", v)
	}

	// An expired list: no name to show, still logged.
	a.InstallLocalModel("no-such-token", 2048)
	waitLog(t, dir, "install (unknown model): FAILED: this list has expired")

	// A refused second install (the suspect for a click that did nothing).
	a.lo.modelBusy.Store(true)
	a.InstallLocalModel(cs[0].Token, 2048)
	waitLog(t, dir, "install moondream:latest: REFUSED: a model install is already running")
	a.lo.modelBusy.Store(false)
}

func TestRemoveIsLogged(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDER_STATE_DIR", dir)
	a, em := installRig(t)
	cs, _ := a.LocalCandidates("library", "moondream")
	a.InstallLocalModel(cs[0].Token, 2048)
	em.wait(t, "local-model:done")
	if v := a.RemoveLocalModel("local-moondream:latest", false); !v.Removed {
		t.Fatalf("remove = %+v", v)
	}
	if log := readLocalLog(t, dir); !strings.Contains(log, "remove moondream:latest: removed") {
		t.Errorf("log:\n%s", log)
	}
	if v := a.LocalLastResult(); v.Kind != "remove" || !v.OK {
		t.Errorf("last = %+v", v)
	}
}

// The log stays small: past its cap it starts again, keeping one old copy.
func TestLocalLogRotates(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDER_STATE_DIR", dir)
	a := localApp(t)
	big := strings.Repeat("x", localLogMax)
	if err := os.WriteFile(filepath.Join(dir, "local-models.log"), []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	a.localLog("hello")
	if log := readLocalLog(t, dir); !strings.Contains(log, "hello") || len(log) > 200 {
		t.Errorf("log not rotated: %d bytes", len(log))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "local-models.log.1")); len(b) != localLogMax {
		t.Errorf("old copy %d bytes", len(b))
	}
}

// The link that failed live: an Install click must end in a pull request at
// the Ollama Commander found, and that Ollama must then list the model.
func TestInstallClickReachesOllama(t *testing.T) {
	t.Setenv("COMMANDER_STATE_DIR", t.TempDir())
	a, em := installRig(t)
	lib, _ := a.LocalCandidates("library", "moondream")
	a.InstallLocalModel(lib[0].Token, 2048)
	em.wait(t, "local-model:done")
	resp, err := http.Get(a.localRT().Cached().Base + "/api/tags")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "moondream:latest") {
		t.Fatalf("Ollama doesn't list the model after install: %s", b)
	}
}

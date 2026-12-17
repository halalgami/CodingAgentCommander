package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/router/qualify"
)

// qualProxy answers /v1/messages. reply decides the assistant content for
// each call (n counts calls from 0).
type qualProxy struct {
	mu     sync.Mutex
	n      int
	bodies []map[string]any
	heads  []http.Header
	reply  func(n int, body map[string]any) []map[string]any
}

func (f *qualProxy) port(t *testing.T) int {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &body)
		f.mu.Lock()
		n := f.n
		f.n++
		f.bodies = append(f.bodies, body)
		f.heads = append(f.heads, r.Header.Clone())
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"type": "message", "role": "assistant", "content": f.reply(n, body)})
	}))
	t.Cleanup(s.Close)
	return s.Listener.Addr().(*net.TCPAddr).Port
}

func text(s string) []map[string]any { return []map[string]any{{"type": "text", "text": s}} }

func toolUse() []map[string]any {
	return []map[string]any{{"type": "tool_use", "id": "toolu_q1", "name": "Read", "input": map[string]any{"file_path": "notes.txt"}}}
}

// hasToolResult reports whether the request carries the code word back.
func hasToolResult(body map[string]any) bool {
	b, _ := json.Marshal(body["messages"])
	return strings.Contains(string(b), "tool_result")
}

func TestQualifyToolsPassesTwoOfThree(t *testing.T) {
	calls := 0
	f := &qualProxy{reply: func(n int, body map[string]any) []map[string]any {
		if !hasToolResult(body) {
			return toolUse()
		}
		calls++
		if calls == 2 { // one bad attempt of three
			return text("I don't know.")
		}
		return text("The code word is periwinkle.")
	}}
	if err := QualifyTools(context.Background(), f.port(t), "k", "local-m"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, b := range f.bodies {
		if b["temperature"] != float64(0) || b["model"] != "local-m" {
			t.Errorf("call %d: temperature=%v model=%v", i, b["temperature"], b["model"])
		}
		if f.heads[i].Get("X-Commander-Tag") != "commander-helper" || f.heads[i].Get("Authorization") != "Bearer k" {
			t.Errorf("call %d headers: %v", i, f.heads[i])
		}
	}
}

func TestQualifyToolsFailsOneOfThree(t *testing.T) {
	calls := 0
	f := &qualProxy{reply: func(n int, body map[string]any) []map[string]any {
		if !hasToolResult(body) {
			return toolUse()
		}
		calls++
		if calls == 1 {
			return text("periwinkle")
		}
		return text("no idea")
	}}
	if err := QualifyTools(context.Background(), f.port(t), "k", "m"); err == nil {
		t.Fatal("1 of 3 passed")
	}
	g := &qualProxy{reply: func(int, map[string]any) []map[string]any { return text("I'll just answer: periwinkle") }}
	if err := QualifyTools(context.Background(), g.port(t), "k", "m"); err == nil {
		t.Fatal("a model that never called the tool passed")
	}
}

func TestQualifyVision(t *testing.T) {
	var sent string
	f := &qualProxy{reply: func(n int, body map[string]any) []map[string]any {
		b, _ := json.Marshal(body["messages"])
		sent = string(b)
		return text("It says " + strings.ToLower(qualify.Word) + ".")
	}}
	if err := QualifyVision(context.Background(), f.port(t), "k", "m"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent, `"type":"image"`) || !strings.Contains(sent, `"media_type":"image/png"`) {
		t.Fatalf("no image block sent: %.200s", sent)
	}
	g := &qualProxy{reply: func(int, map[string]any) []map[string]any { return text("I can't see images.") }}
	if err := QualifyVision(context.Background(), g.port(t), "k", "m"); err == nil {
		t.Fatal("an admission passed the vision check")
	}
}

// TestMain doubles as a fake litellm for StartScratch.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_LITELLM") == "1" {
		port := ""
		for i, a := range os.Args {
			if a == "--port" && i+1 < len(os.Args) {
				port = os.Args[i+1]
			}
		}
		http.HandleFunc("/health/liveliness", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `"I'm alive!"`) })
		_ = http.ListenAndServe("127.0.0.1:"+port, nil)
		return
	}
	os.Exit(m.Run())
}

func TestStartScratchIsSeparateAndStops(t *testing.T) {
	exe, _ := os.Executable()
	t.Setenv("COMMANDER_LITELLM", exe)
	t.Setenv("FAKE_LITELLM", "1")
	dir := t.TempDir()
	m := config.Model{ID: "local-x", Provider: config.ProviderOllamaLocal, Upstream: "ollama_chat/x", APIBase: "http://127.0.0.1:1", NumCtx: 8192}
	port, key, stop, err := StartScratch(context.Background(), []config.Model{m}, nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if port == 0 || key == "" {
		t.Fatalf("port=%d key=%q", port, key)
	}
	yml, _ := os.ReadFile(dir + "/litellm.yaml")
	if !strings.Contains(string(yml), "model_name: local-x") {
		t.Fatalf("yaml:\n%s", yml)
	}
	stop()
	time.Sleep(100 * time.Millisecond)
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("scratch proxy still listening after stop")
	}
}

// Review 4: after two failures a third try can't change the result.
func TestQualifyStopsOnceItCannotPass(t *testing.T) {
	f := &qualProxy{reply: func(int, map[string]any) []map[string]any { return text("no") }}
	if err := QualifyVision(context.Background(), f.port(t), "k", "m"); err == nil {
		t.Fatal("passed")
	}
	if f.n != 2 {
		t.Fatalf("%d attempts, want 2", f.n)
	}
}

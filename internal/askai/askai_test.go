package askai

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func pairAt(a []string, k, v string) bool {
	i := slices.Index(a, k)
	return i >= 0 && i+1 < len(a) && a[i+1] == v
}

func TestArgvNoToolsNoSettings(t *testing.T) {
	a := Argv("haiku", "{}")
	if a[0] != "-p" {
		t.Fatalf("-p first: %v", a)
	}
	// The prompt goes on stdin, never argv (Windows .cmd shims split argv at newlines).
	for _, f := range []string{"--no-session-persistence", "--strict-mcp-config"} {
		if !slices.Contains(a, f) {
			t.Fatalf("missing %s in %v", f, a)
		}
	}
	for _, kv := range [][2]string{
		{"--model", "haiku"}, {"--output-format", "json"}, {"--setting-sources", ""},
		{"--tools", ""}, {"--max-turns", "3"}, {"--json-schema", "{}"}, {"--permission-mode", "default"},
	} {
		if !pairAt(a, kv[0], kv[1]) {
			t.Fatalf("missing %s %q in %v", kv[0], kv[1], a)
		}
	}
}

func TestDecode(t *testing.T) {
	cases := []struct {
		name, in, want, err string
	}{
		{"structured", `{"result":"x","structured_output":{"a":1}}`, `{"a":1}`, ""},
		{"result text", `{"result":"{\"a\":2}"}`, `{"a":2}`, ""},
		{"fenced result", "{\"result\":\"```json\\n{\\\"a\\\":3}\\n```\"}", `{"a":3}`, ""},
		{"is_error", `{"is_error":true,"result":"Credit balance is too low"}`, "", "Credit balance"},
		{"api status", `{"api_error_status":429,"result":"rate"}`, "", "429"},
		{"not json", `hello`, "", "not JSON"},
		{"result not json", `{"result":"sorry, no"}`, "", "no structured answer"},
	}
	for _, c := range cases {
		got, err := Decode([]byte(c.in))
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("%s: err %v, want containing %q", c.name, err, c.err)
			}
			continue
		}
		if err != nil || string(got) != c.want {
			t.Fatalf("%s: got %s %v, want %s", c.name, got, err, c.want)
		}
	}
}

func TestClaudeRunsInEmptyDirWithoutClaudeEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fake")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-claude")
	// Prints the cwd listing and whether CLAUDE_CODE_FOO leaked, as structured output.
	os.WriteFile(bin, []byte(`#!/bin/sh
n=$(ls -A | wc -l | tr -d ' ')
in=$(cat)
printf '{"structured_output":{"files":%s,"leak":"%s","tok":"%s","stdin":"%s"}}' "$n" "$CLAUDECODE$CLAUDE_CODE_ENTRYPOINT" "$CLAUDE_CODE_OAUTH_TOKEN" "$in"
`), 0o755)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "tok")
	out, err := Claude{Bin: bin}.Run(context.Background(), "haiku", "PROMPT & more", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"files":0,"leak":"","tok":"tok","stdin":"PROMPT & more"}` {
		t.Fatalf("got %s", out)
	}
}

func TestMergeEnvReplacesAndDropsSessionMarkers(t *testing.T) {
	got := mergeEnv(
		[]string{"ANTHROPIC_BASE_URL=old", "CLAUDECODE=1", "PATH=/bin"},
		map[string]string{"ANTHROPIC_BASE_URL": "new", "ANTHROPIC_MODEL": "m"},
	)
	n := 0
	for _, kv := range got {
		if strings.HasPrefix(kv, "ANTHROPIC_BASE_URL=") {
			n++
			if kv != "ANTHROPIC_BASE_URL=new" {
				t.Fatalf("base url not replaced: %q", kv)
			}
		}
		if strings.HasPrefix(kv, "CLAUDECODE=") {
			t.Fatalf("session marker kept: %v", got)
		}
	}
	if n != 1 {
		t.Fatalf("want exactly one ANTHROPIC_BASE_URL, got %d in %v", n, got)
	}
	if !slices.Contains(got, "ANTHROPIC_MODEL=m") || !slices.Contains(got, "PATH=/bin") {
		t.Fatalf("missing entries: %v", got)
	}
}

func TestMergeEnvDropsStrayRoutingKeys(t *testing.T) {
	got := mergeEnv(
		[]string{"ANTHROPIC_AUTH_TOKEN=stray", "ANTHROPIC_BASE_URL=http://x", "PATH=/bin"},
		map[string]string{"ANTHROPIC_MODEL": "m"},
	)
	for _, kv := range got {
		if strings.HasPrefix(kv, "ANTHROPIC_AUTH_TOKEN=") || strings.HasPrefix(kv, "ANTHROPIC_BASE_URL=") {
			t.Fatalf("stray routing key survived: %v", got)
		}
	}
	if !slices.Contains(got, "ANTHROPIC_MODEL=m") || !slices.Contains(got, "PATH=/bin") {
		t.Fatalf("missing entries: %v", got)
	}
	// nil extra: identical to cleanEnv (Asturlab behaviour).
	if !slices.Equal(mergeEnv([]string{"ANTHROPIC_AUTH_TOKEN=a", "CLAUDECODE=1"}, nil), []string{"ANTHROPIC_AUTH_TOKEN=a"}) {
		t.Fatal("nil extra must behave like cleanEnv")
	}
}

func TestRunEnvReachesChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fake")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-claude")
	os.WriteFile(bin, []byte(`#!/bin/sh
cat >/dev/null
printf '{"structured_output":{"model":"%s","tok":"%s"}}' "$ANTHROPIC_MODEL" "$ANTHROPIC_AUTH_TOKEN"
`), 0o755)
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "stray")
	out, err := Claude{Bin: bin}.RunEnv(context.Background(), "haiku", map[string]string{"ANTHROPIC_MODEL": "m1"}, "p", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"model":"m1","tok":""}` {
		t.Fatalf("got %s", out)
	}
}

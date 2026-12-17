//go:build !windows

package tmux

import (
	"os"
	"testing"
	"time"
)

// A window whose saved record was lost can be re-identified from its own
// process: the Claude session id from its start command, and Commander's tag
// and model from the environment it was launched with.
func TestWindowOriginReadsLaunchFacts(t *testing.T) {
	isolatedTmux(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := NewExecHost()
	w, err := h.Launch(LaunchSpec{SessionName: "commander_test_origin", WindowName: "o", Dir: t.TempDir(),
		Env: map[string]string{"COMMANDER_TAG": "ad119d4664a40cc5", "ANTHROPIC_MODEL": "claude-opus-5-5",
			"CMDR_TEST_IDLE": "1"},
		Command: []string{exe, "--session-id", "5573ed2e-8008-4101-a1a6-6dc93559289e"}})
	if err != nil {
		t.Fatal(err)
	}
	var o Origin
	var ok bool
	for i := 0; i < 20 && !ok; i++ { // the pane's process may not be up yet
		o, ok = h.WindowOrigin(w.ID)
		time.Sleep(50 * time.Millisecond)
	}
	want := Origin{SessionID: "5573ed2e-8008-4101-a1a6-6dc93559289e", Tag: "ad119d4664a40cc5", Model: "claude-opus-5-5"}
	if !ok || o != want {
		t.Fatalf("got %+v, %v; want %+v", o, ok, want)
	}
}

func TestParseOrigin(t *testing.T) {
	cases := []struct {
		start, env string
		want       Origin
	}{
		{"claude --resume b16c94e2-4546-42ee-9860-9790101fb40f",
			"claude --resume b16c94e2-4546-42ee-9860-9790101fb40f HOME=/u COMMANDER_TAG=57f3c1d787df7392 ANTHROPIC_MODEL=claude-opus-5-5 TERM=x",
			Origin{SessionID: "b16c94e2-4546-42ee-9860-9790101fb40f", Tag: "57f3c1d787df7392", Model: "claude-opus-5-5"}},
		{"claude --session-id=0d958796-a86e-43ce-a3dd-e4d3002de76a",
			"claude ANTHROPIC_BASE_URL=http://127.0.0.1:4000 ANTHROPIC_MODEL=qwen3 COMMANDER_TAG=e8bbd04431ad0b42",
			Origin{SessionID: "0d958796-a86e-43ce-a3dd-e4d3002de76a", Tag: "e8bbd04431ad0b42", Model: "qwen3", Routed: true}},
		// argv comes before environ in ps output: text in an argument (a room
		// name in --append-system-prompt) must not beat the real variable.
		{"claude --session-id 5573ed2e-8008-4101-a1a6-6dc93559289e",
			"claude --append-system-prompt room a COMMANDER_TAG=00 ANTHROPIC_MODEL=evil x HOME=/u COMMANDER_TAG=ad119d4664a40cc5 ANTHROPIC_MODEL=claude-opus-5-5",
			Origin{SessionID: "5573ed2e-8008-4101-a1a6-6dc93559289e", Tag: "ad119d4664a40cc5", Model: "claude-opus-5-5"}},
		// A tag-looking word inside another variable is not the tag.
		{"claude", "claude NOTE=XCOMMANDER_TAG=ffff", Origin{}},
	}
	for _, c := range cases {
		if got := parseOrigin(c.start, c.env); got != c.want {
			t.Errorf("parseOrigin(%q, %q) = %+v; want %+v", c.start, c.env, got, c.want)
		}
	}
}

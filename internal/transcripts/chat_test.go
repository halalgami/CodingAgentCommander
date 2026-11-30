package transcripts

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const chatFixture = `{"type":"user","isMeta":true,"message":{"role":"user","content":"<local-command-caveat>ignore</local-command-caveat>"}}
{"type":"user","message":{"role":"user","content":"<command-name>/clear</command-name>"}}
{"type":"user","timestamp":"2026-11-20T15:40:08Z","message":{"role":"user","content":"مرحبا، أصلح الخطأ في 3 ملفات"}}
{"type":"assistant","timestamp":"2026-11-20T15:40:10Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"}]}}
{"type":"assistant","timestamp":"2026-11-20T15:40:11Z","message":{"role":"assistant","content":[{"type":"text","text":"Looking."}]}}
{"type":"assistant","timestamp":"2026-11-20T15:40:12Z","message":{"role":"assistant","content":[{"type":"tool_use","name":"Read","input":{}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"file body"}]}}
{"type":"assistant","timestamp":"2026-11-20T15:40:13Z","message":{"role":"assistant","content":[{"type":"text","text":"Fixed."}]}}
{"type":"user","isSidechain":true,"message":{"role":"user","content":"subagent brief"}}
{"type":"user","isCompactSummary":true,"message":{"role":"user","content":"This session is being continued"}}
{"type":"ai-title","aiTitle":"Old title"}
{"type":"user","timestamp":"2026-11-20T16:00:00Z","message":{"role":"user","content":[{"type":"text","text":"thanks"}]}}
{"type":"ai-title","aiTitle":"Fix the bug"}
not json
`

func writeChat(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "sid-1.jsonl")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadChatKeepsOnlyTheConversation(t *testing.T) {
	info, msgs, err := ReadChat(writeChat(t, chatFixture))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range msgs {
		got = append(got, m.Role+":"+m.Text)
	}
	want := []string{"user:مرحبا، أصلح الخطأ في 3 ملفات", "assistant:Looking.\n\nFixed.", "user:thanks"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("messages\n got %q\nwant %q", got, want)
	}
	if msgs[0].Time != "2026-11-20T15:40:08Z" {
		t.Errorf("time = %q", msgs[0].Time)
	}
	if info.ID != "sid-1" || info.Title != "Fix the bug" || info.FirstPrompt != "مرحبا، أصلح الخطأ في 3 ملفات" || info.Messages != 3 {
		t.Errorf("info = %+v", info)
	}
	if info.Updated == "" {
		t.Error("updated empty")
	}
}

func TestReadChatCapsMessageCountAndLength(t *testing.T) {
	var b strings.Builder
	long := strings.Repeat("x", MaxChatText+50)
	for i := 0; i < MaxChatMessages+10; i++ {
		b.WriteString(`{"type":"user","message":{"role":"user","content":"` + long + `"}}` + "\n")
		b.WriteString(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"ok"}]}}` + "\n")
	}
	info, msgs, err := ReadChat(writeChat(t, b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != MaxChatMessages {
		t.Errorf("kept %d messages, want the last %d", len(msgs), MaxChatMessages)
	}
	if info.Messages != 2*(MaxChatMessages+10) {
		t.Errorf("count = %d", info.Messages)
	}
	if msgs[len(msgs)-1].Text != "ok" {
		t.Errorf("not the newest messages")
	}
	if n := len([]rune(msgs[0].Text)); n > MaxChatText+1 {
		t.Errorf("text not capped: %d runes", n)
	}
}

func TestReadChatKeepsRealPromptsThatStartWithAnAngleBracket(t *testing.T) {
	body := `{"type":"user","message":{"role":"user","content":"<system-reminder>x</system-reminder>"}}
{"type":"user","message":{"role":"user","content":"<task-notification>done</task-notification>"}}
{"type":"user","message":{"role":"user","content":"<bash-input>ls</bash-input>"}}
{"type":"user","message":{"role":"user","content":"<local-command-stdout>ok</local-command-stdout>"}}
{"type":"user","message":{"role":"user","content":"<div class=\"x\">why is this centred?</div>"}}
{"type":"user","message":{"role":"user","content":"<- this arrow is wrong"}}
`
	_, msgs, err := ReadChat(writeChat(t, body))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range msgs {
		got = append(got, m.Text)
	}
	want := []string{`<div class="x">why is this centred?</div>`, "<- this arrow is wrong"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestReadChatSkipsOverLongLinesWithoutLosingTheRest(t *testing.T) {
	huge := `{"type":"user","message":{"role":"user","content":"` + strings.Repeat("a", MaxLine+10) + `"}}`
	body := `{"type":"user","message":{"role":"user","content":"before"}}` + "\n" + huge + "\n" +
		`{"type":"user","message":{"role":"user","content":"after"}}` + "\n"
	_, msgs, err := ReadChat(writeChat(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Text != "before" || msgs[1].Text != "after" {
		t.Fatalf("msgs = %d %+v", len(msgs), msgs)
	}
}

func TestReadLineBoundsMemoryOnOverLongLines(t *testing.T) {
	huge := strings.Repeat("a", MaxLine*3) + "\nnext\n"
	br := bufio.NewReaderSize(strings.NewReader(huge), 256*1024)
	var scratch []byte
	line, scratch, over, err := readLine(br, scratch)
	if err != nil || !over || line != nil {
		t.Fatalf("first: over=%v err=%v len=%d", over, err, len(line))
	}
	// append's growth overshoots MaxLine a little; the point is that a 3x
	// MaxLine line does not cost 3x MaxLine.
	if cap(scratch) >= 2*MaxLine {
		t.Errorf("scratch grew to %d for a %d-byte line", cap(scratch), 3*MaxLine)
	}
	line, _, over, err = readLine(br, scratch)
	if err != nil || over || string(line) != "next\n" {
		t.Fatalf("second: %q over=%v err=%v", line, over, err)
	}
}

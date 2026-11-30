package transcripts

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ChatMsg is one human-readable turn of a transcript: what the user typed or
// what Claude answered in prose. Tool calls, tool results, thinking, meta and
// subagent lines are left out — the point is to reread the conversation, not
// to replay it.
type ChatMsg struct {
	Role string `json:"role"` // "user" | "assistant"
	Text string `json:"text"`
	Time string `json:"time"` // RFC 3339 as written in the transcript, or ""
}

// ChatInfo describes a transcript well enough to choose it for resuming.
type ChatInfo struct {
	ID          string `json:"id"`          // the claude session id (file name)
	Title       string `json:"title"`       // Claude Code's latest ai-title, or ""
	FirstPrompt string `json:"firstPrompt"` // first thing the user typed
	Updated     string `json:"updated"`     // file mtime, RFC 3339
	Messages    int    `json:"messages"`    // all messages, before the cap below
	Running     bool   `json:"running"`     // set by the app: a live window owns it
}

// A viewer shows the tail of a conversation; a 40 MB transcript should not
// arrive in the webview whole.
const (
	MaxChatMessages = 400
	MaxChatText     = 20000 // runes per message
)

type chatLine struct {
	Type             string `json:"type"`
	IsMeta           bool   `json:"isMeta"`
	IsSidechain      bool   `json:"isSidechain"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	Timestamp        string `json:"timestamp"`
	AiTitle          string `json:"aiTitle"`
	Message          struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type chatBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// text returns the prose of a message body: a bare string, or the text blocks
// of a block list.
func (l chatLine) text() string {
	c := l.Message.Content
	if len(c) == 0 {
		return ""
	}
	if c[0] == '"' {
		var s string
		_ = json.Unmarshal(c, &s)
		return strings.TrimSpace(s)
	}
	var blocks []chatBlock
	if json.Unmarshal(c, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, strings.TrimSpace(b.Text))
		}
	}
	return strings.Join(parts, "\n\n")
}

func capText(s string) string {
	if r := []rune(s); len(r) > MaxChatText {
		return string(r[:MaxChatText]) + "…"
	}
	return s
}

// harnessTag matches the tagged lines Claude Code writes as "user" turns —
// slash commands and their output, ! shell input/output, reminders, hook
// output, background-task notifications. A real prompt can start with "<"
// too (pasted HTML, "<- this"), so only these names are hidden.
var harnessTag = regexp.MustCompile(`^<(command-[a-z-]+|local-command-[a-z-]+|bash-(input|stdout|stderr)|system-reminder|task-notification|user-prompt-submit-hook|persisted-output)[\s>/]`)

// readLine returns the next line (with its '\n', if any) as a view that is
// valid until the next call. A line longer than MaxLine is consumed without
// being kept: over is true and line is nil, so memory stays bounded by
// MaxLine plus one reader buffer however long the line is.
func readLine(br *bufio.Reader, scratch []byte) (line, _ []byte, over bool, err error) {
	b, err := br.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		return b, scratch, false, err
	}
	scratch = append(scratch[:0], b...)
	for err == bufio.ErrBufferFull {
		b, err = br.ReadSlice('\n')
		if !over && len(scratch)+len(b) <= MaxLine {
			scratch = append(scratch, b...)
		} else {
			over = true
		}
	}
	if over {
		return nil, scratch[:0], true, err
	}
	return scratch, scratch, false, err
}

// ReadChat reads a transcript's conversation. Claude writes each content
// block of one answer as its own line, so consecutive assistant prose is
// joined into one message. Only the last MaxChatMessages are returned.
func ReadChat(path string) (ChatInfo, []ChatMsg, error) {
	info := ChatInfo{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl")}
	f, err := os.Open(path)
	if err != nil {
		return info, nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil {
		info.Updated = fi.ModTime().UTC().Format(time.RFC3339)
	}

	var msgs []ChatMsg
	br := bufio.NewReaderSize(f, 256*1024)
	var scratch []byte
	for {
		b, s, over, readErr := readLine(br, scratch)
		scratch = s
		if len(b) > 0 && !over {
			var l chatLine
			if json.Unmarshal(b, &l) == nil {
				switch {
				case l.Type == "ai-title" && l.AiTitle != "":
					info.Title = l.AiTitle
				case (l.Type == "user" || l.Type == "assistant") && !l.IsMeta && !l.IsSidechain && !l.IsCompactSummary:
					t := l.text()
					// Slash commands, their output and harness caveats are
					// tagged lines the user never typed as prose.
					if t == "" || (l.Type == "user" && (harnessTag.MatchString(t) || strings.HasPrefix(t, "[Request interrupted"))) {
						break
					}
					if n := len(msgs); n > 0 && l.Type == "assistant" && msgs[n-1].Role == "assistant" {
						msgs[n-1].Text = capText(msgs[n-1].Text + "\n\n" + t)
						break
					}
					if l.Type == "user" && info.FirstPrompt == "" {
						info.FirstPrompt = capText(t)
					}
					info.Messages++
					msgs = append(msgs, ChatMsg{Role: l.Type, Text: capText(t), Time: l.Timestamp})
					if len(msgs) > 2*MaxChatMessages {
						msgs = append(msgs[:0:0], msgs[len(msgs)-MaxChatMessages:]...)
					}
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return info, nil, readErr
		}
	}
	if len(msgs) > MaxChatMessages {
		msgs = msgs[len(msgs)-MaxChatMessages:]
	}
	return info, msgs, nil
}

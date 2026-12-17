package router

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/router/qualify"
)

// qualifyTag marks qualification requests like the proxy's own helper calls
// (capability.HelperTag), so the capability layer leaves them alone.
const qualifyTag = "commander-helper"

// qualifyAttempts and qualifyNeed: a check passes on 2 of 3 tries, since a
// small local model fumbles a single try now and then.
const (
	qualifyAttempts = 3
	qualifyNeed     = 2
)

func randomKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type msgBlock = map[string]any

func callMessages(ctx context.Context, port int, key string, body map[string]any) ([]msgBlock, error) {
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/v1/messages", port), bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("X-Commander-Tag", qualifyTag)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %.300s", resp.Status, raw)
	}
	var out struct {
		Content []msgBlock `json:"content"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Content, nil
}

func textOf(blocks []msgBlock) string {
	var sb strings.Builder
	for _, b := range blocks {
		if b["type"] == "text" {
			sb.WriteString(fmt.Sprint(b["text"]))
		}
	}
	return sb.String()
}

var readTool = map[string]any{
	"name":        "Read",
	"description": "Read a text file and return its contents.",
	"input_schema": map[string]any{"type": "object", "required": []string{"file_path"},
		"properties": map[string]any{"file_path": map[string]any{"type": "string"}}},
}

// toolRoundTrip is one realtrip: the model must call Read, then read the
// tool's answer back.
func toolRoundTrip(ctx context.Context, port int, key, model string) error {
	user := msgBlock{"role": "user", "content": "Use the Read tool to read notes.txt, then tell me the code word it contains."}
	first, err := callMessages(ctx, port, key, map[string]any{"model": model, "max_tokens": 512, "temperature": 0,
		"tools": []any{readTool}, "messages": []any{user}})
	if err != nil {
		return err
	}
	var use msgBlock
	for _, b := range first {
		if b["type"] == "tool_use" {
			use = b
			break
		}
	}
	if use == nil {
		return fmt.Errorf("no tool call")
	}
	second, err := callMessages(ctx, port, key, map[string]any{"model": model, "max_tokens": 512, "temperature": 0,
		"tools": []any{readTool}, "messages": []any{user,
			msgBlock{"role": "assistant", "content": first},
			msgBlock{"role": "user", "content": []any{msgBlock{"type": "tool_result", "tool_use_id": use["id"],
				"content": "The code word is PERIWINKLE."}}},
		}})
	if err != nil {
		return err
	}
	if !strings.Contains(strings.ToLower(textOf(second)), "periwinkle") {
		return fmt.Errorf("didn't use the tool's answer")
	}
	return nil
}

func passes(ctx context.Context, try func() error) error {
	var last error
	ok, failed := 0, 0
	for i := 0; i < qualifyAttempts; i++ {
		if err := try(); err != nil {
			last = err
			failed++
		} else {
			ok++
		}
		if ok >= qualifyNeed {
			return nil
		}
		if failed > qualifyAttempts-qualifyNeed {
			return last // can't reach qualifyNeed any more
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return last
}

// QualifyTools passes when the model completes the tool round trip on 2 of
// 3 attempts.
func QualifyTools(ctx context.Context, port int, key, model string) error {
	if err := passes(ctx, func() error { return toolRoundTrip(ctx, port, key, model) }); err != nil {
		return fmt.Errorf("no tool calls: %w", err)
	}
	return nil
}

// QualifyVision passes when the model reads the word in the fixed image on 2
// of 3 attempts. An "I can't see it" answer fails.
func QualifyVision(ctx context.Context, port int, key, model string) error {
	img := base64.StdEncoding.EncodeToString(qualify.PNG)
	try := func() error {
		out, err := callMessages(ctx, port, key, map[string]any{"model": model, "max_tokens": 64, "temperature": 0,
			"messages": []any{msgBlock{"role": "user", "content": []any{
				msgBlock{"type": "image", "source": msgBlock{"type": "base64", "media_type": "image/png", "data": img}},
				msgBlock{"type": "text", "text": "What single word is written in this image? Reply with the word only."},
			}}}})
		if err != nil {
			return err
		}
		if !strings.Contains(strings.ToUpper(textOf(out)), qualify.Word) {
			return fmt.Errorf("read %q", textOf(out))
		}
		return nil
	}
	if err := passes(ctx, try); err != nil {
		return fmt.Errorf("didn't read the test image: %w", err)
	}
	return nil
}

package capability

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// SearchOutcome is what happened to one search request.
type SearchOutcome struct {
	Label     string // backend label
	Attempted bool   // a backend was called
	Results   []SearchResult
	Note      string // shown instead of results (off, guard, failure)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// SearchResponse builds the Anthropic Messages response Claude Code's
// WebSearch expects (C-E2): a server_tool_use block, a web_search_tool_result
// block (title and url are what Claude Code reads), then a text block that
// carries the snippets to the main model (C-E3). A search that was never run
// (off, guard, no key) is a text block alone, so Claude Code shows "Did no
// searches" rather than claiming a search.
func SearchResponse(model, q string, o SearchOutcome) map[string]any {
	var content []any
	requests := 0
	if o.Attempted {
		requests = 1
		id := "srvtoolu_cmdr_" + randHex(6)
		content = append(content, map[string]any{"type": "server_tool_use", "id": id, "name": "web_search", "input": map[string]any{"query": q}})
		if o.Note != "" {
			content = append(content, map[string]any{"type": "web_search_tool_result", "tool_use_id": id,
				"content": map[string]any{"type": "web_search_tool_result_error", "error_code": "unavailable"}})
		} else {
			items := []any{}
			for _, r := range o.Results {
				items = append(items, map[string]any{"type": "web_search_result", "title": r.Title, "url": r.URL, "encrypted_content": "", "page_age": nil})
			}
			content = append(content, map[string]any{"type": "web_search_tool_result", "tool_use_id": id, "content": items})
		}
	}
	text := o.Note
	if text == "" {
		if len(o.Results) == 0 {
			text = "No results were found (" + o.Label + ")."
		} else {
			var b strings.Builder
			b.WriteString("Search results (" + o.Label + "):")
			for i, r := range o.Results {
				fmt.Fprintf(&b, "\n\n%d. %s\n%s", i+1, r.Title, r.URL)
				if r.Snippet != "" {
					b.WriteString("\n" + r.Snippet)
				}
			}
			text = b.String()
		}
	}
	content = append(content, map[string]any{"type": "text", "text": text})
	return map[string]any{
		"id": "msg_cmdr_" + randHex(8), "type": "message", "role": "assistant", "model": model,
		"content": content, "stop_reason": "end_turn", "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 0, "output_tokens": 0, "server_tool_use": map[string]any{"web_search_requests": requests}},
	}
}

func writeEvent(w io.Writer, typ string, data map[string]any) error {
	data["type"] = typ
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b)
	return err
}

// WriteSSE streams resp as Anthropic server-sent events. A server_tool_use
// block starts with empty input and gets its input as one input_json_delta
// (Claude Code reads the query from it); a web_search_tool_result block
// arrives whole in content_block_start (Claude Code reads it there).
func WriteSSE(w io.Writer, resp map[string]any) error {
	start := map[string]any{}
	for k, v := range resp {
		start[k] = v
	}
	start["content"] = []any{}
	start["stop_reason"] = nil
	start["usage"] = map[string]any{"input_tokens": 0, "output_tokens": 0}
	if err := writeEvent(w, "message_start", map[string]any{"message": start}); err != nil {
		return err
	}
	content, _ := resp["content"].([]any)
	for i, c := range content {
		block, _ := c.(map[string]any)
		switch block["type"] {
		case "server_tool_use":
			first := map[string]any{"type": "server_tool_use", "id": block["id"], "name": block["name"], "input": map[string]any{}}
			if err := writeEvent(w, "content_block_start", map[string]any{"index": i, "content_block": first}); err != nil {
				return err
			}
			in, _ := json.Marshal(block["input"])
			if err := writeEvent(w, "content_block_delta", map[string]any{"index": i, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(in)}}); err != nil {
				return err
			}
		case "text":
			if err := writeEvent(w, "content_block_start", map[string]any{"index": i, "content_block": map[string]any{"type": "text", "text": ""}}); err != nil {
				return err
			}
			if err := writeEvent(w, "content_block_delta", map[string]any{"index": i, "delta": map[string]any{"type": "text_delta", "text": block["text"]}}); err != nil {
				return err
			}
		default:
			if err := writeEvent(w, "content_block_start", map[string]any{"index": i, "content_block": block}); err != nil {
				return err
			}
		}
		if err := writeEvent(w, "content_block_stop", map[string]any{"index": i}); err != nil {
			return err
		}
	}
	usage, _ := resp["usage"].(map[string]any)
	if err := writeEvent(w, "message_delta", map[string]any{
		"delta": map[string]any{"stop_reason": resp["stop_reason"], "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": 0, "server_tool_use": usage["server_tool_use"]},
	}); err != nil {
		return err
	}
	return writeEvent(w, "message_stop", map[string]any{})
}

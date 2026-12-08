package capability

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

// HelperTag marks the proxy's own helper calls, so the hook doesn't run the
// capability layer on them.
const HelperTag = "commander-helper"

// describePrompt asks a vision model for what a coding assistant needs.
const describePrompt = "Describe this image for a coding assistant that cannot see it. Transcribe any text exactly. Be concise."

// ProxyDescriber calls the helper model through Commander's own LiteLLM proxy,
// so Bedrock, Ollama Cloud and (phase D) local helpers need no new client.
type ProxyDescriber struct {
	target func() (baseURL, masterKey string)
	client *http.Client
}

// NewProxyDescriber returns a Describer. target is read per call: the proxy's
// port and key are known only once it is running.
func NewProxyDescriber(target func() (baseURL, masterKey string)) *ProxyDescriber {
	return &ProxyDescriber{target: target, client: &http.Client{Timeout: 90 * time.Second}}
}

// Describe returns the helper's description of one image.
func (p *ProxyDescriber) Describe(ctx context.Context, helper config.Model, mediaType, data string) (string, error) {
	base, key := p.target()
	if base == "" {
		return "", fmt.Errorf("the model proxy isn't running")
	}
	body, _ := json.Marshal(map[string]any{
		"model": helper.ID, "max_tokens": 1024,
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": mediaType, "data": data}},
			map[string]any{"type": "text", "text": describePrompt},
		}}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("X-Commander-Tag", HelperTag)
	resp, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		msg := string(raw)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return "", fmt.Errorf("helper returned %d: %s", resp.StatusCode, msg)
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("helper reply unreadable: %w", err)
	}
	var parts []string
	for _, c := range out.Content {
		if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
			parts = append(parts, strings.TrimSpace(c.Text))
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("helper returned no text")
	}
	return strings.Join(parts, "\n"), nil
}

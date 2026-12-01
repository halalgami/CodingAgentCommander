package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ProbeKind is what a pre-launch probe concluded about a routed model.
type ProbeKind string

const (
	ProbeOK          ProbeKind = "ok"
	ProbeAuth        ProbeKind = "auth"        // key rejected
	ProbeBilling     ProbeKind = "billing"     // out of credit / quota
	ProbeNoModel     ProbeKind = "no_model"    // provider has no such model, or no access
	ProbeUnreachable ProbeKind = "unreachable" // endpoint cannot be reached
	// ProbeUnsure covers rate limits, timeouts, and anything unrecognised. The
	// probe cannot tell a broken route from a rejection of the probe itself
	// (a provider refusing max_tokens: 1, say), so these never block a launch.
	ProbeUnsure ProbeKind = "unsure"
)

// Blocks reports whether a launch should stop on this result.
func (k ProbeKind) Blocks() bool {
	switch k {
	case ProbeAuth, ProbeBilling, ProbeNoModel, ProbeUnreachable:
		return true
	}
	return false
}

// ProbeResult is the outcome of one probe. Detail is the provider's own error
// message, trimmed, for showing under the plain-English summary.
type ProbeResult struct {
	Kind   ProbeKind
	Status int
	Detail string
}

// maxDetail bounds Detail: provider errors can carry whole stack traces.
const maxDetail = 300

// Probe sends one 1-token request for modelID through the LiteLLM proxy on
// port — the same /v1/messages route Claude Code will use — and classifies the
// answer. LiteLLM's /health/liveliness only proves the proxy process is up;
// this proves proxy → provider → model, which is where real launches fail
// (no credit, wrong endpoint, no model access) behind LiteLLM's generic
// "Invalid API key".
//
// The caller's ctx bounds the whole probe; a deadline is reported as unsure.
func Probe(ctx context.Context, port int, masterKey, modelID string) ProbeResult {
	body, _ := json.Marshal(map[string]any{
		"model":      modelID,
		"max_tokens": 1,
		"messages":   []map[string]string{{"role": "user", "content": "ping"}},
	})
	url := fmt.Sprintf("http://localhost:%d/v1/messages", port)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return ProbeResult{Kind: ProbeUnsure, Detail: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+masterKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// The proxy itself is local and was just health-checked, so a transport
		// error here is a timeout or a proxy hiccup, not the provider's verdict.
		return ProbeResult{Kind: ProbeUnsure, Detail: trim(err.Error())}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 300 {
		return ProbeResult{Kind: ProbeOK, Status: resp.StatusCode}
	}
	msg := stripRouting(errorMessage(raw))
	return ProbeResult{Kind: classify(resp.StatusCode, msg), Status: resp.StatusCode, Detail: trim(msg)}
}

// errorMessage pulls error.message out of either error shape LiteLLM emits —
// OpenAI-style {"error":{"message"}} and Anthropic-style {"type":"error",
// "error":{"message"}} share that path — falling back to the raw body.
func errorMessage(raw []byte) string {
	var b struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &b) == nil && b.Error.Message != "" {
		return b.Error.Message
	}
	return strings.TrimSpace(string(raw))
}

// stripRouting drops the routing suffix LiteLLM appends to every error
// (". Received Model Group=<name>\nAvailable Model Group Fallbacks=…"). It
// echoes the user's model name, which is not the provider's verdict — a model
// called "…-quota" must not read as billing — and it is noise in the detail.
func stripRouting(msg string) string {
	if i := strings.Index(msg, "Received Model Group="); i >= 0 {
		msg = strings.TrimRight(strings.TrimSpace(msg[:i]), ".")
	}
	return strings.TrimSpace(msg)
}

// classify maps a status and provider message to a kind. The provider's text
// is checked before the status, because neither LiteLLM's status nor its error
// class is reliable:
//   - OpenAI reports an empty account as 429 insufficient_quota, which must
//     read as billing, not "rate limited, try later".
//   - LiteLLM wraps EVERY ollama_chat failure — bad key, missing model, usage
//     limit — as "APIConnectionError" with HTTP 500, so neither that class
//     name nor the 500 says anything about reachability.
//
// The texts below were recorded from the pinned LiteLLM runtime
// (testdata/litellm-1.83.9-errors.json).
func classify(status int, msg string) ProbeKind {
	m := strings.ToLower(msg)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(m, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("credit", "billing", "quota", "insufficient_funds", "insufficient balance", "payment", "usage limit"):
		return ProbeBilling
	case has("authenticationerror", "invalid api key", "invalid_api_key", "incorrect api key", "unauthorized", "permissiondenied"):
		return ProbeAuth
	case has("model_not_found", "does not exist", "no such model", "not found for", "requires a subscription",
		"access to this model") || (has("model") && has("not found")):
		return ProbeNoModel
	case has("cannot connect to host", "connect call failed", "connection refused", "nodename nor servname",
		"no such host", "name resolution", "name or service not known", "getaddrinfo failed", "certificate verify failed"):
		return ProbeUnreachable
	case status == http.StatusPaymentRequired:
		return ProbeBilling
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return ProbeAuth
	case status == http.StatusNotFound:
		return ProbeNoModel
	}
	return ProbeUnsure
}

func trim(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxDetail {
		return string(r[:maxDetail]) + "…"
	}
	return s
}

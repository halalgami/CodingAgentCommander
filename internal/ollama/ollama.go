// Package ollama discovers the models Ollama Cloud serves, via the native
// GET /api/tags endpoint.
//
// The listing is anonymous: ollama.com answers /api/tags without an API key, so
// discovery works before the user has stored one. That is convenient and it is
// also a gap — nothing here validates the key, so a wrong or revoked key first
// surfaces as a 401 from the proxy at turn time.
//
// There is no built-in catalog. Ollama retires its cloud lineup on a scale of
// weeks (an entire generation went away on 2026-07-15), so a hardcoded list
// would ship stale; live discovery is the only listing this package offers.
package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Model is one discovered Ollama Cloud model ready to add to the catalog. ID is
// the upstream model name exactly as Ollama reports it, tag and all.
type Model struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Capabilities as Ollama lists them ("completion", "tools", "thinking",
	// "vision", ...). Empty means the listing didn't say.
	Capabilities []string `json:"capabilities"`
	// Remote: served by ollama.com through the local daemon (remote_host /
	// remote_model set, or a ":cloud"/"-cloud" tag). Never a local model.
	Remote bool `json:"remote"`
}

// isCloudTag reports a tag the local daemon forwards to ollama.com.
func isCloudTag(name string) bool {
	return strings.HasSuffix(name, ":cloud") || strings.HasSuffix(name, "-cloud")
}

// Arch is what memory estimation needs from a model's metadata: the layer
// count, the KV heads summed over layers (a per-layer array is summed, a
// scalar multiplied by the layer count), the per-head key and value widths
// (defaulting to embedding_length / head_count) and the trained context.
type Arch struct {
	Blocks, KVSum, KeyLen, ValLen, CtxLen int
}

// ArchFromKV reads Arch from GGUF-style metadata ("general.architecture",
// "<arch>.block_count", ...). get returns a number, or a []any of numbers.
// Nil when the architecture or the layer count is missing.
func ArchFromKV(get func(key string) (any, bool)) *Arch {
	av, ok := get("general.architecture")
	arch, _ := av.(string)
	if !ok || arch == "" {
		return nil
	}
	num := func(k string) int {
		v, ok := get(arch + "." + k)
		if !ok {
			return 0
		}
		return toInt(v)
	}
	a := Arch{Blocks: num("block_count"), CtxLen: num("context_length")}
	if a.Blocks <= 0 {
		return nil
	}
	if v, ok := get(arch + ".attention.head_count_kv"); ok {
		if arr, isArr := v.([]any); isArr {
			for _, x := range arr {
				a.KVSum += toInt(x)
			}
		} else {
			a.KVSum = toInt(v) * a.Blocks
		}
	} else {
		a.KVSum = num("attention.head_count") * a.Blocks
	}
	a.KeyLen, a.ValLen = num("attention.key_length"), num("attention.value_length")
	if heads := num("attention.head_count"); heads > 0 {
		def := num("embedding_length") / heads
		if a.KeyLen == 0 {
			a.KeyLen = def
		}
		if a.ValLen == 0 {
			a.ValLen = def
		}
	}
	if a.KVSum == 0 || a.KeyLen+a.ValLen == 0 {
		// The metadata doesn't say (some newer formats): the fit is unknown,
		// never "no KV cache".
		return nil
	}
	return &a
}

func toInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case uint64:
		return int(x)
	case uint32:
		return int(x)
	case int32:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	}
	return 0
}

// ErrKeyRejected reports that the upstream refused the API key.
var ErrKeyRejected = errors.New("API key rejected")

// verifyModel is a model name that cannot exist upstream. VerifyKey names it on
// purpose: Ollama checks authorization BEFORE it looks the model up, so a
// request for a nonexistent model separates the two answers cleanly — 401 means
// the key is bad, 404 means the key is good and only the model was missing —
// without running a generation or spending any quota.
const verifyModel = "__commander_key_check__"

// VerifyKey reports whether the stored key is accepted by Ollama Cloud.
//
// This exists because discovery is anonymous: /api/tags answers without a key,
// so a successful listing says nothing about whether the key works. Without
// this check the first sign of a wrong or revoked key is a 401 from the proxy
// mid-turn, inside a session the user has already opened.
//
// Only an explicit 401/403 returns ErrKeyRejected. Anything else — including a
// 5xx or a transport failure — is inconclusive and returns nil: refusing to
// launch because ollama.com had a bad minute would be worse than the problem
// this guards against.
func VerifyKey(ctx context.Context, apiBase, key string) error {
	if key == "" {
		return ErrKeyRejected
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	url := strings.TrimSuffix(apiBase, "/") + "/api/chat"
	body := `{"model":"` + verifyModel + `","messages":[],"stream":false}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil // inconclusive, not a rejection
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body) // drain for keep-alive reuse
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ErrKeyRejected
	}
	return nil
}

// ListModels fetches {apiBase}/api/tags. No Authorization header: the endpoint
// is anonymous, and sending a key would imply a validation this does not do.
func ListModels(ctx context.Context, apiBase string) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	url := strings.TrimSuffix(apiBase, "/") + "/api/tags"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama discovery: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body) // drain for keep-alive reuse
		return nil, fmt.Errorf("ollama discovery: %s from %s", resp.Status, url)
	}
	var body struct {
		Models []struct {
			Name         string   `json:"name"`
			Capabilities []string `json:"capabilities"`
			RemoteHost   string   `json:"remote_host"`
			RemoteModel  string   `json:"remote_model"`
		} `json:"models"`
	}
	// Cap the body: apiBase is user-supplied, and an unbounded decode would let
	// a wrong host exhaust memory.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("ollama discovery: decode: %w", err)
	}
	out := make([]Model, 0, len(body.Models))
	for _, m := range body.Models {
		if m.Name == "" {
			continue
		}
		out = append(out, Model{ID: m.Name, Label: "Ollama · " + m.Name, Capabilities: m.Capabilities,
			Remote: m.RemoteHost != "" || m.RemoteModel != "" || isCloudTag(m.Name)})
	}
	return out, nil
}

// Info is what /api/show reports about one model.
type Info struct {
	// ContextLength from the first model_info key ending ".context_length"
	// (sorted); 0 if none.
	ContextLength int
	Capabilities  []string
	// ThinkingLevels as published, in order, normalised: JSON false -> "off",
	// true -> "on", strings kept. Nil when the model publishes none.
	ThinkingLevels []string
	// ThinkingDefault normalised the same way; "" when none is published.
	ThinkingDefault string
	// Remote: answered by ollama.com through the local daemon (see Model).
	Remote bool
	// Arch from model_info; nil when it doesn't say (Ollama Cloud).
	Arch *Arch
}

var (
	// maxShowBody caps an /api/show response. A local Ollama can include the
	// model's whole vocabulary in model_info, far over 1 MiB; ollama.com's
	// answers are a few KB. Var so tests can shrink it.
	maxShowBody int64 = 32 << 20
	// showAllDeadline bounds one Discover's worth of /api/show calls, so a
	// slow upstream can't hang the drawer. Var for tests.
	showAllDeadline = 20 * time.Second
)

// showTimeout bounds a single /api/show call.
const showTimeout = 15 * time.Second

// Show fetches {apiBase}/api/show for name. Anonymous, like the listing.
func Show(ctx context.Context, apiBase, name string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, showTimeout)
	defer cancel()
	reqBody, _ := json.Marshal(map[string]string{"model": name})
	url := strings.TrimSuffix(apiBase, "/") + "/api/show"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(reqBody)))
	if err != nil {
		return Info{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Info{}, fmt.Errorf("ollama show %s: %w", name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return Info{}, fmt.Errorf("ollama show %s: %s", name, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxShowBody+1))
	if err != nil {
		return Info{}, fmt.Errorf("ollama show %s: %w", name, err)
	}
	if int64(len(raw)) > maxShowBody {
		return Info{}, fmt.Errorf("ollama show %s: response over %d bytes", name, maxShowBody)
	}
	// Decode only what we use; model_info values stay raw so a huge
	// tokenizer array is never unpacked.
	var body struct {
		Capabilities []string                   `json:"capabilities"`
		ModelInfo    map[string]json.RawMessage `json:"model_info"`
		Thinking     *struct {
			Values  []any `json:"values"`
			Default any   `json:"default"`
		} `json:"thinking"`
		RemoteHost  string `json:"remote_host"`
		RemoteModel string `json:"remote_model"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return Info{}, fmt.Errorf("ollama show %s: decode: %w", name, err)
	}
	info := Info{Capabilities: body.Capabilities,
		Remote: body.RemoteHost != "" || body.RemoteModel != "" || isCloudTag(name)}
	// Only the architecture keys are decoded (small values); the vocabulary
	// arrays in model_info are never unpacked.
	info.Arch = ArchFromKV(func(k string) (any, bool) {
		raw, ok := body.ModelInfo[k]
		if !ok || len(raw) > 1<<16 {
			return nil, false
		}
		var v any
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.UseNumber()
		if d.Decode(&v) != nil {
			return nil, false
		}
		if arr, isArr := v.([]any); isArr {
			return arr, true
		}
		return v, true
	})
	keys := make([]string, 0, len(body.ModelInfo))
	for k := range body.ModelInfo {
		if strings.HasSuffix(k, ".context_length") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		var n int
		if json.Unmarshal(body.ModelInfo[k], &n) == nil && n > 0 {
			info.ContextLength = n
			break
		}
	}
	if body.Thinking != nil {
		for _, v := range body.Thinking.Values {
			if l := thinkingLevel(v); l != "" {
				info.ThinkingLevels = append(info.ThinkingLevels, l)
			}
		}
		info.ThinkingDefault = thinkingLevel(body.Thinking.Default)
	}
	return info, nil
}

// thinkingLevel normalises one published thinking value.
func thinkingLevel(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "on"
		}
		return "off"
	case string:
		return x
	default:
		return ""
	}
}

// ShowAll runs Show for every name, at most 6 at a time, within one overall
// deadline. Failures and calls cut off by the deadline are omitted: the caller
// leaves those catalog rows as they are.
func ShowAll(ctx context.Context, apiBase string, names []string) map[string]Info {
	ctx, cancel := context.WithTimeout(ctx, showAllDeadline)
	defer cancel()
	out := map[string]Info{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, n := range names {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			info, err := Show(ctx, apiBase, name)
			if err != nil {
				return
			}
			mu.Lock()
			out[name] = info
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	return out
}

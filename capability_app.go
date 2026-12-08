package main

// Capability layer endpoints (spec §6.2). The LiteLLM hook posts image and
// document blocks to /capability/blocks, and the proxy sends Claude Code's
// WebSearch side call to /capability/anthropic/v1/messages (the
// commander-websearch model entry, C-E11). Both resolve the session's profile
// from its tag, which Claude Code sends as X-Commander-Tag.

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/halalgami/CodingAgentCommander/internal/capability"
	"github.com/halalgami/CodingAgentCommander/internal/config"
	"github.com/halalgami/CodingAgentCommander/internal/hookmgr"
	"github.com/halalgami/CodingAgentCommander/internal/profile"
	"github.com/halalgami/CodingAgentCommander/internal/secrets"
)

// capModelHeader carries the session's model on the rerouted search call (the
// request's own model is then commander-websearch).
const capModelHeader = "X-Commander-Model"

// capState is the capability layer's per-run state. Guarded by mu.
type capState struct {
	mu      sync.Mutex
	token   string
	svc     *capability.Service
	reg     map[string]*capSessionRec
	noticed map[string]bool // tag|kind
	// searcherFor picks the backend for a session; tests replace it.
	searcherFor func(e profile.Effective) (s capability.Searcher, label, note string)
}

// capSessionRec is one routed session. Provider is recorded at launch so the
// AWS guard never depends on the model still being in the catalog.
type capSessionRec struct{ Profile, Model, Provider string }

// capInit sets up the layer with a fresh per-run token.
func (a *App) capInit(svc *capability.Service) {
	a.caps.mu.Lock()
	defer a.caps.mu.Unlock()
	a.caps.token = randomHex(24)
	a.caps.svc = svc
	a.caps.reg = map[string]*capSessionRec{}
	a.caps.noticed = map[string]bool{}
	a.caps.searcherFor = a.defaultSearcher
}

// proxyTarget is the running LiteLLM proxy's base URL and key, for helper calls.
func (a *App) proxyTarget() (string, string) {
	if a.router == nil || !a.router.Running() || a.router.Port == 0 {
		return "", ""
	}
	return "http://127.0.0.1:" + strconv.Itoa(a.router.Port), a.masterKey
}

// capSessionsPath is the hook's per-session state (reasoning mode).
// COMMANDER_STATE_DIR overrides the directory (tests set it, so a test run
// never rewrites a live install's file).
func (a *App) capSessionsPath() string {
	return filepath.Join(a.stateDir(), "capability-sessions.json")
}

// registerCapSession records a routed session's profile and rewrites the
// hook's state file.
func (a *App) registerCapSession(tag, profileID, modelID string) {
	if tag == "" {
		return
	}
	a.caps.mu.Lock()
	if a.caps.reg == nil {
		a.caps.reg = map[string]*capSessionRec{}
	}
	provider := capModel(a.cfgSnapshot(), modelID).Provider
	a.caps.reg[tag] = &capSessionRec{Profile: profileID, Model: modelID, Provider: provider}
	a.caps.mu.Unlock()
	a.writeCapSessions()
}

// unregisterCapSession forgets a closed session.
func (a *App) unregisterCapSession(tag string) {
	a.caps.mu.Lock()
	delete(a.caps.reg, tag)
	a.caps.mu.Unlock()
	a.writeCapSessions()
}

func (a *App) capSession(tag string) *capSessionRec {
	a.caps.mu.Lock()
	defer a.caps.mu.Unlock()
	if r, ok := a.caps.reg[tag]; ok {
		c := *r
		return &c
	}
	return nil
}

// rebuildCapRegistry restores live routed sessions after a restart, from the
// window records (their tags and profiles survive in windows.json).
func (a *App) rebuildCapRegistry() {
	if a.windows == nil {
		return
	}
	a.caps.mu.Lock()
	if a.caps.reg == nil {
		a.caps.reg = map[string]*capSessionRec{}
	}
	for _, r := range a.windows.All() {
		if r.Tag != "" && r.Profile != "" {
			a.caps.reg[r.Tag] = &capSessionRec{Profile: r.Profile, Model: r.Model, Provider: r.Provider}
		}
	}
	a.caps.mu.Unlock()
	a.writeCapSessions()
}

func (a *App) cfgSnapshot() config.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// writeCapSessions writes {tag: {"reasoning": "off"|"follow"}} for the hook
// (0600, atomic). Called whenever a session or a profile changes.
func (a *App) writeCapSessions() {
	cfg := a.cfgSnapshot()
	out := map[string]map[string]string{}
	a.caps.mu.Lock()
	for tag, r := range a.caps.reg {
		e := profile.Effect(profile.Resolve(cfg, r.Profile), capModel(cfg, r.Model), cfg.Models)
		out[tag] = map[string]string{"reasoning": e.Reasoning}
	}
	a.caps.mu.Unlock()
	b, _ := json.Marshal(out)
	p := a.capSessionsPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, p)
}

func capModel(cfg config.Config, id string) config.Model {
	for _, m := range cfg.Models {
		if m.ID == id {
			return m
		}
	}
	return config.Model{ID: id, Label: id}
}

// capEffective is the profile that applies to a request. An unknown tag (a
// session from before this build, a subagent without the header) or a helper
// call gets the default profile with the AWS guard forced on.
func (a *App) capEffective(tag, modelID string) profile.Effective {
	cfg := a.cfgSnapshot()
	sess := a.capSession(tag)
	var p config.Profile
	if sess == nil || tag == capability.HelperTag || !profileExists(cfg, sess.Profile) {
		// Unknown session, helper call, or a profile deleted while the
		// session runs: the default profile, with the guard forced on.
		p = profile.Resolve(cfg, "")
		p.AWSGuard = true
	} else {
		p = profile.Resolve(cfg, sess.Profile)
	}
	if modelID == "" && sess != nil {
		modelID = sess.Model
	}
	m := capModel(cfg, modelID)
	if m.Provider == "" {
		// The model left the catalog while the proxy still serves it: use the
		// provider recorded at launch, else assume AWS so the guard holds.
		m.Provider = config.ProviderBedrock
		if sess != nil && sess.Provider != "" {
			m.Provider = sess.Provider
		}
	}
	return profile.Effect(p, m, cfg.Models)
}

// capNotice emits each notice once per session and kind.
func (a *App) capNotice(tag string, ns []capability.Notice) {
	for _, n := range ns {
		k := tag + "|" + n.Kind
		a.caps.mu.Lock()
		if a.caps.noticed == nil {
			a.caps.noticed = map[string]bool{}
		}
		seen := a.caps.noticed[k]
		a.caps.noticed[k] = true
		a.caps.mu.Unlock()
		if seen || a.emitter == nil {
			continue
		}
		a.emitter.Emit("capability:notice", map[string]string{"tag": tag, "session": a.sessionNameByTag(tag), "message": n.Message})
	}
}

func (a *App) sessionNameByTag(tag string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.sessions {
		if s.Tag == tag {
			return s.Name
		}
	}
	return "A session"
}

func tokenOK(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// capRoutes registers the capability endpoints on Commander's loopback mux.
func (a *App) capRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/capability/blocks", a.capBlocksHandler)
	mux.HandleFunc("/capability/anthropic/v1/messages", a.capAnthropicHandler)
}

func (a *App) capBlocksHandler(w http.ResponseWriter, r *http.Request) {
	a.caps.mu.Lock()
	token, svc := a.caps.token, a.caps.svc
	a.caps.mu.Unlock()
	// Bearer header only: a token in the query string would land in logs.
	if r.Method != http.MethodPost || !tokenOK(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), token) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		Tag    string             `json:"tag"`
		Model  string             `json:"model"`
		Blocks []capability.Block `json:"blocks"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&req); err != nil || svc == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	e := a.capEffective(req.Tag, req.Model)
	reps, notices := svc.Rewrite(r.Context(), e, req.Blocks)
	a.capNotice(req.Tag, notices)
	for i, b := range req.Blocks {
		status := "ok"
		if reps[i].Keep {
			status = "native"
		}
		log.Printf("capability: tag=%s kind=%s bytes=%d backend=mac status=%s", req.Tag, b.Kind, len(b.Data), status)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"replacements": reps})
}

func (a *App) capAnthropicHandler(w http.ResponseWriter, r *http.Request) {
	a.caps.mu.Lock()
	token, pick := a.caps.token, a.caps.searcherFor
	a.caps.mu.Unlock()
	if r.Method != http.MethodPost || !tokenOK(r.Header.Get("x-api-key"), token) {
		http.Error(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid key"}}`, http.StatusUnauthorized)
		return
	}
	var body map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	tag, model := r.Header.Get(hookmgr.TagHeader), r.Header.Get(capModelHeader)
	e := a.capEffective(tag, model)
	q, allow, block := capability.Query(body)
	o, backend, status := a.runSearch(r.Context(), e, pick, q, allow, block)
	log.Printf("capability: tag=%s kind=search bytes=%d backend=%s status=%s", tag, len(q), backend, status)
	if model == "" {
		model = e.Model.ID
	}
	resp := capability.SearchResponse(model, q, o)
	if stream, _ := body["stream"].(bool); stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		_ = capability.WriteSSE(w, resp)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// runSearch runs (or explains not running) one search.
func (a *App) runSearch(ctx context.Context, e profile.Effective, pick func(profile.Effective) (capability.Searcher, string, string),
	q string, allow, block []string) (o capability.SearchOutcome, backend, status string) {
	switch {
	case e.SearchBlocked == profile.BlockedGuard:
		return capability.SearchOutcome{Note: capability.GuardNote(e.Profile.Name)}, "none", "guard"
	case e.Search == config.SearchOff:
		return capability.SearchOutcome{Note: capability.OffNote(e.Profile.Name)}, "none", "off"
	}
	s, label, note := pick(e)
	if s == nil {
		return capability.SearchOutcome{Label: label, Note: note}, e.Search, "unavailable"
	}
	res, err := s.Search(ctx, q, allow, block)
	if err != nil {
		return capability.SearchOutcome{Label: label, Attempted: true, Note: capability.FailNote(label, err.Error())}, e.Search, "error"
	}
	return capability.SearchOutcome{Label: label, Attempted: true, Results: res}, e.Search, "ok"
}

// defaultSearcher builds the profile's backend from stored keys. A missing key
// or unsupported region is explained in the note; nothing is called.
func (a *App) defaultSearcher(e profile.Effective) (capability.Searcher, string, string) {
	cfg := a.cfgSnapshot()
	switch e.Search {
	case config.SearchOllama:
		key, _ := secrets.Get(config.OllamaKeyEnv)
		if key == "" {
			return nil, capability.OllamaLabel, capability.NoKeyNote
		}
		base := config.OllamaDefaultAPIBase
		if p, ok := cfg.ProviderByType(config.ProviderOllama); ok && p.APIBase != "" {
			base = p.APIBase
		}
		return capability.NewOllamaSearcher(key, base), capability.OllamaLabel, ""
	case config.SearchAgentCore:
		ak, _ := secrets.Get(config.AWSAccessKeyEnv)
		sk, _ := secrets.Get(config.AWSSecretKeyEnv)
		tok, _ := secrets.Get(config.AWSSessionTokenEnv)
		if ak == "" || sk == "" {
			return nil, capability.AgentCoreLabel, "Web search needs AWS keys (Providers → AWS Bedrock)."
		}
		region := "us-east-1"
		if p, ok := cfg.ProviderByType(config.ProviderBedrock); ok && p.Region != "" {
			region = p.Region
		}
		s, err := capability.NewAgentCoreSearcher(aws.Credentials{AccessKeyID: ak, SecretAccessKey: sk, SessionToken: tok}, region, "")
		if err != nil {
			return nil, capability.AgentCoreLabel, err.Error() + ", so no search was run."
		}
		return s, capability.AgentCoreLabel, ""
	}
	return nil, "", "Web search is off, so no search was run."
}

func profileExists(cfg config.Config, id string) bool {
	for _, p := range profile.All(cfg) {
		if id != "" && p.ID == id {
			return true
		}
	}
	return false
}

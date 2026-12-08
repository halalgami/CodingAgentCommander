package capability

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

// Search limits: results kept per search, characters kept per snippet.
const (
	MaxResults    = 8
	MaxSnippet    = 400
	searchTimeout = 30 * time.Second
)

// Backend labels, as shown in results and notes.
const (
	OllamaLabel    = "Ollama web search"
	AgentCoreLabel = "AWS AgentCore web search"
)

// SearchResult is one hit.
type SearchResult struct{ Title, URL, Snippet string }

// Searcher runs one web search.
type Searcher interface {
	Search(ctx context.Context, query string, allow, block []string) ([]SearchResult, error)
}

// queryPrefix is how Claude Code phrases its search side call (C-E1).
const queryPrefix = "Perform a web search for the query: "

// Query reads the search text and domain filters from Claude Code's WebSearch
// side call.
func Query(body map[string]any) (q string, allow, block []string) {
	msgs, _ := body["messages"].([]any)
	for i := len(msgs) - 1; i >= 0 && q == ""; i-- {
		m, _ := msgs[i].(map[string]any)
		if m["role"] != "user" {
			continue
		}
		switch c := m["content"].(type) {
		case string:
			q = c
		case []any:
			var parts []string
			for _, b := range c {
				if bm, ok := b.(map[string]any); ok && bm["type"] == "text" {
					if s, ok := bm["text"].(string); ok {
						parts = append(parts, s)
					}
				}
			}
			q = strings.Join(parts, "\n")
		}
	}
	q = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), queryPrefix))
	tools, _ := body["tools"].([]any)
	for _, t := range tools {
		tm, _ := t.(map[string]any)
		if typ, _ := tm["type"].(string); !strings.HasPrefix(typ, "web_search_") {
			continue
		}
		allow = strs(tm["allowed_domains"])
		block = strs(tm["blocked_domains"])
	}
	return q, allow, block
}

func strs(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, x...)
	}
	return out
}

func trimSnippet(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= MaxSnippet {
		return s
	}
	return string(r[:MaxSnippet-1]) + "…"
}

func hostMatches(raw string, domains []string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, d := range domains {
		d = strings.ToLower(strings.TrimPrefix(d, "."))
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// OllamaSearcher calls Ollama's web search API (C-E6). Queries go to ollama.com.
type OllamaSearcher struct {
	key, base string
	client    *http.Client
}

// NewOllamaSearcher returns a searcher for base (https://ollama.com).
func NewOllamaSearcher(key, base string) *OllamaSearcher {
	return &OllamaSearcher{key: key, base: strings.TrimRight(base, "/"), client: &http.Client{Timeout: searchTimeout}}
}

// Search runs the query. Ollama has no domain filters, so they are applied to
// the results here.
func (o *OllamaSearcher) Search(ctx context.Context, q string, allow, block []string) ([]SearchResult, error) {
	want := MaxResults
	if len(allow)+len(block) > 0 {
		want = 10 // Ollama's maximum: leave room for filtered-out hits
	}
	body, _ := json.Marshal(map[string]any{"query": q, "max_results": want})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.base+"/api/web_search", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+o.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.client.Do(req)
	if err != nil {
		return nil, errors.New("Ollama couldn't be reached")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return nil, errors.New("the Ollama API key was refused")
	case resp.StatusCode == 429:
		return nil, errors.New("rate limited by Ollama")
	case resp.StatusCode != 200:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out struct {
		Results []struct{ Title, URL, Content string } `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, errors.New("unreadable reply")
	}
	var res []SearchResult
	for _, r := range out.Results {
		if (len(allow) > 0 && !hostMatches(r.URL, allow)) || hostMatches(r.URL, block) {
			continue
		}
		res = append(res, SearchResult{Title: r.Title, URL: r.URL, Snippet: trimSnippet(r.Content)})
		if len(res) == MaxResults {
			break
		}
	}
	return res, nil
}

// agentCoreRegions are where AgentCore web search runs (C-E7).
var agentCoreRegions = map[string]bool{
	"us-east-1": true, "us-east-2": true, "us-west-2": true,
	"eu-west-1": true, "ap-northeast-1": true, "ap-southeast-2": true,
}

// AgentCoreRegionSupported reports whether AgentCore web search runs in region.
func AgentCoreRegionSupported(region string) bool { return agentCoreRegions[region] }

// AgentCoreSearcher calls Bedrock AgentCore's InvokeWebSearch (C-E7). Queries
// stay inside AWS.
type AgentCoreSearcher struct {
	creds    aws.Credentials
	region   string
	endpoint string
	client   *http.Client
}

// NewAgentCoreSearcher returns a searcher for region. endpoint overrides the
// regional endpoint (tests); empty means the real one.
func NewAgentCoreSearcher(creds aws.Credentials, region, endpoint string) (*AgentCoreSearcher, error) {
	if !agentCoreRegions[region] {
		return nil, fmt.Errorf("AgentCore web search isn't available in %s", region)
	}
	if endpoint == "" {
		endpoint = "https://bedrock-agentcore." + region + ".amazonaws.com"
	}
	return &AgentCoreSearcher{creds: creds, region: region, endpoint: strings.TrimRight(endpoint, "/"), client: &http.Client{Timeout: searchTimeout}}, nil
}

// Search runs the query, passing domain filters to AgentCore.
func (a *AgentCoreSearcher) Search(ctx context.Context, q string, allow, block []string) ([]SearchResult, error) {
	if r := []rune(q); len(r) > 200 {
		q = string(r[:200])
	}
	payload := map[string]any{"searchQuery": q, "maxResults": MaxResults}
	if len(allow)+len(block) > 0 {
		df := map[string]any{}
		if len(allow) > 0 {
			df["include"] = allow
		}
		if len(block) > 0 {
			df["exclude"] = block
		}
		payload["filters"] = map[string]any{"domainFilter": df}
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint+"/web-search/web-search.v1/invoke", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	sum := sha256.Sum256(body)
	if err := v4.NewSigner().SignHTTP(ctx, a.creds, req, hex.EncodeToString(sum[:]), "bedrock-agentcore", a.region, time.Now()); err != nil {
		return nil, errors.New("request couldn't be signed")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, errors.New("AWS couldn't be reached")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 403:
		return nil, errors.New("missing permission bedrock-agentcore:InvokeWebSearch")
	case resp.StatusCode == 429:
		return nil, errors.New("throttled by AWS")
	case resp.StatusCode != 200:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out struct {
		Results []struct{ Title, URL, Text string } `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, errors.New("unreadable reply")
	}
	var res []SearchResult
	for _, r := range out.Results {
		res = append(res, SearchResult{Title: r.Title, URL: r.URL, Snippet: trimSnippet(r.Text)})
		if len(res) == MaxResults {
			break
		}
	}
	return res, nil
}

// Fixed notes for searches that weren't run or failed.
func OffNote(profileName string) string {
	return "Web search is off in profile " + profileName + ", so no search was run."
}

func GuardNote(profileName string) string {
	return "Web search is blocked by the AWS guard in profile " + profileName + " for this AWS session, so no search was run."
}

func FailNote(label, reason string) string {
	return "Web search failed (" + label + ": " + reason + "). No results were returned."
}

// NoKeyNote is for Ollama search without an Ollama key.
const NoKeyNote = "Web search needs an Ollama API key (Providers → Ollama Cloud)."

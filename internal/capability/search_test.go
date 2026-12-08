package capability

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func searchBody(q string, allow, block []any) map[string]any {
	tool := map[string]any{"type": "web_search_20250305", "name": "web_search", "max_uses": 8}
	if allow != nil {
		tool["allowed_domains"] = allow
	}
	if block != nil {
		tool["blocked_domains"] = block
	}
	return map[string]any{
		"model": "ollama-glm-5.3", "stream": true, "tools": []any{tool},
		"messages": []any{map[string]any{"role": "user", "content": "Perform a web search for the query: " + q}},
	}
}

func TestQueryStripsPrefix(t *testing.T) {
	q, _, _ := Query(searchBody("go 1.26 release notes", nil, nil))
	if q != "go 1.26 release notes" {
		t.Errorf("%q", q)
	}
	// Content as text blocks, no prefix.
	b := map[string]any{"messages": []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "plain words"}}}}}
	if q, _, _ := Query(b); q != "plain words" {
		t.Errorf("%q", q)
	}
}

func TestQueryDomains(t *testing.T) {
	_, allow, block := Query(searchBody("x", []any{"go.dev"}, []any{"spam.example"}))
	if len(allow) != 1 || allow[0] != "go.dev" || len(block) != 1 || block[0] != "spam.example" {
		t.Errorf("%v %v", allow, block)
	}
}

func TestOllamaSearcherRequestAndTrim(t *testing.T) {
	var got map[string]any
	var auth, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		var res []map[string]string
		for i := 0; i < 10; i++ {
			host := "ok.example"
			if i == 0 {
				host = "spam.example"
			}
			res = append(res, map[string]string{"title": fmt.Sprintf("T%d", i), "url": fmt.Sprintf("https://%s/%d", host, i), "content": strings.Repeat("y", 900)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": res})
	}))
	defer srv.Close()
	out, err := NewOllamaSearcher("sk-o", srv.URL).Search(context.Background(), "q1", nil, []string{"spam.example"})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/api/web_search" || auth != "Bearer sk-o" || got["query"] != "q1" {
		t.Errorf("path %q auth %q body %v", path, auth, got)
	}
	if len(out) != 8 {
		t.Fatalf("want 8 results, got %d", len(out))
	}
	for _, r := range out {
		if strings.Contains(r.URL, "spam.example") || len([]rune(r.Snippet)) > 400 {
			t.Errorf("%+v", r)
		}
	}
}

func TestOllamaSearcherAllowList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"results":[{"title":"a","url":"https://docs.go.dev/x","content":"c"},{"title":"b","url":"https://other.example/y","content":"c"}]}`)
	}))
	defer srv.Close()
	out, err := NewOllamaSearcher("k", srv.URL).Search(context.Background(), "q", []string{"go.dev"}, nil)
	if err != nil || len(out) != 1 || out[0].Title != "a" {
		t.Errorf("%+v %v", out, err)
	}
}

func TestOllamaSearcherRefusedKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	_, err := NewOllamaSearcher("bad", srv.URL).Search(context.Background(), "q", nil, nil)
	if err == nil || err.Error() != "the Ollama API key was refused" {
		t.Errorf("%v", err)
	}
}

var testCreds = aws.Credentials{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "secret"}

func TestAgentCoreSearcherSigned(t *testing.T) {
	var got map[string]any
	var path, authz string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, authz = r.URL.Path, r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		_, _ = io.WriteString(w, `{"results":[{"title":"A","url":"https://a.example","text":"`+strings.Repeat("z", 500)+`","publishedAt":"2026-11-01"}]}`)
	}))
	defer srv.Close()
	s, err := NewAgentCoreSearcher(testCreds, "us-east-1", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := strings.Repeat("q", 250)
	out, err := s.Search(context.Background(), q, []string{"go.dev"}, []string{"bad.example"})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/web-search/web-search.v1/invoke" || !strings.HasPrefix(authz, "AWS4-HMAC-SHA256") || !strings.Contains(authz, "/us-east-1/bedrock-agentcore/aws4_request") {
		t.Errorf("path %q authz %q", path, authz)
	}
	if len([]rune(got["searchQuery"].(string))) != 200 || got["maxResults"] != float64(8) {
		t.Errorf("body %v", got)
	}
	df := got["filters"].(map[string]any)["domainFilter"].(map[string]any)
	if df["include"].([]any)[0] != "go.dev" || df["exclude"].([]any)[0] != "bad.example" {
		t.Errorf("filters %v", df)
	}
	if len(out) != 1 || len([]rune(out[0].Snippet)) > 400 || out[0].URL != "https://a.example" {
		t.Errorf("%+v", out)
	}
}

func TestAgentCoreRegionUnsupported(t *testing.T) {
	_, err := NewAgentCoreSearcher(testCreds, "me-south-1", "")
	if err == nil || err.Error() != "AgentCore web search isn't available in me-south-1" {
		t.Errorf("%v", err)
	}
}

func TestAgentCore403Message(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer srv.Close()
	s, _ := NewAgentCoreSearcher(testCreds, "us-west-2", srv.URL)
	_, err := s.Search(context.Background(), "q", nil, nil)
	if err == nil || err.Error() != "missing permission bedrock-agentcore:InvokeWebSearch" {
		t.Errorf("%v", err)
	}
}

func TestSearchResponseShape(t *testing.T) {
	resp := SearchResponse("ollama-glm-5.3", "q1", SearchOutcome{Label: "Ollama web search", Attempted: true, Results: []SearchResult{
		{Title: "One", URL: "https://one.example", Snippet: "first"}, {Title: "Two", URL: "https://two.example", Snippet: "second"}}})
	content := resp["content"].([]any)
	if len(content) != 3 {
		t.Fatalf("%v", content)
	}
	stu := content[0].(map[string]any)
	res := content[1].(map[string]any)
	txt := content[2].(map[string]any)
	if stu["type"] != "server_tool_use" || stu["name"] != "web_search" || stu["input"].(map[string]any)["query"] != "q1" ||
		!strings.HasPrefix(stu["id"].(string), "srvtoolu_cmdr_") {
		t.Errorf("stu %v", stu)
	}
	items := res["content"].([]any)
	if res["type"] != "web_search_tool_result" || res["tool_use_id"] != stu["id"] || len(items) != 2 ||
		items[0].(map[string]any)["title"] != "One" || items[1].(map[string]any)["url"] != "https://two.example" {
		t.Errorf("result %v", res)
	}
	want := "Search results (Ollama web search):\n\n1. One\nhttps://one.example\nfirst\n\n2. Two\nhttps://two.example\nsecond"
	if txt["type"] != "text" || txt["text"] != want {
		t.Errorf("text %q", txt["text"])
	}
	if resp["stop_reason"] != "end_turn" || resp["usage"].(map[string]any)["server_tool_use"].(map[string]any)["web_search_requests"] != 1 {
		t.Errorf("resp %v", resp)
	}
}

func TestSearchOffNote(t *testing.T) {
	resp := SearchResponse("m", "q", SearchOutcome{Note: OffNote("Mine")})
	content := resp["content"].([]any)
	if len(content) != 1 || content[0].(map[string]any)["text"] != "Web search is off in profile Mine, so no search was run." {
		t.Errorf("%v", content)
	}
	if resp["usage"].(map[string]any)["server_tool_use"].(map[string]any)["web_search_requests"] != 0 {
		t.Errorf("no search ran: %v", resp["usage"])
	}
}

func TestSearchBlockedByGuard(t *testing.T) {
	if GuardNote("Ollama Cloud first") != "Web search is blocked by the AWS guard in profile Ollama Cloud first for this AWS session, so no search was run." {
		t.Error(GuardNote("Ollama Cloud first"))
	}
}

func TestSearchFailureShape(t *testing.T) {
	resp := SearchResponse("m", "q", SearchOutcome{Label: "AWS AgentCore web search", Attempted: true,
		Note: FailNote("AWS AgentCore web search", "missing permission bedrock-agentcore:InvokeWebSearch")})
	content := resp["content"].([]any)
	if len(content) != 3 {
		t.Fatalf("%v", content)
	}
	res := content[1].(map[string]any)["content"].(map[string]any)
	if res["type"] != "web_search_tool_result_error" || res["error_code"] != "unavailable" {
		t.Errorf("%v", res)
	}
	if content[2].(map[string]any)["text"] != "Web search failed (AWS AgentCore web search: missing permission bedrock-agentcore:InvokeWebSearch). No results were returned." {
		t.Errorf("%v", content[2])
	}
}

func TestWriteSSESequence(t *testing.T) {
	resp := SearchResponse("m", "hello", SearchOutcome{Label: "L", Attempted: true, Results: []SearchResult{{Title: "A", URL: "https://a.example", Snippet: "s"}}})
	var buf bytes.Buffer
	if err := WriteSSE(&buf, resp); err != nil {
		t.Fatal(err)
	}
	var events []string
	var datas []map[string]any
	sc := bufio.NewScanner(&buf)
	for sc.Scan() {
		line := sc.Text()
		if ev, ok := strings.CutPrefix(line, "event: "); ok {
			events = append(events, ev)
		}
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			var m map[string]any
			if err := json.Unmarshal([]byte(d), &m); err != nil {
				t.Fatal(err)
			}
			datas = append(datas, m)
		}
	}
	want := []string{"message_start", "content_block_start", "content_block_delta", "content_block_stop",
		"content_block_start", "content_block_stop", "content_block_start", "content_block_delta", "content_block_stop",
		"message_delta", "message_stop"}
	if strings.Join(events, ",") != strings.Join(want, ",") {
		t.Fatalf("events %v", events)
	}
	for i, d := range datas {
		if d["type"] != events[i] {
			t.Errorf("event %d type %v != %s", i, d["type"], events[i])
		}
	}
	if datas[1]["content_block"].(map[string]any)["input"].(map[string]any)["query"] != nil {
		t.Error("server_tool_use must start with empty input")
	}
	if pj := datas[2]["delta"].(map[string]any)["partial_json"]; pj != `{"query":"hello"}` {
		t.Errorf("partial_json %v", pj)
	}
	if items := datas[4]["content_block"].(map[string]any)["content"].([]any); len(items) != 1 {
		t.Errorf("result must arrive whole in content_block_start: %v", datas[4])
	}
	if datas[7]["delta"].(map[string]any)["text"] == "" {
		t.Error("text delta empty")
	}
}

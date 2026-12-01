package router

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeProxy answers /v1/messages with a fixed status and body, recording the
// request so the test can check what the probe sent.
func fakeProxy(t *testing.T, status int, body string) (port int, got *http.Request, gotBody *map[string]any) {
	t.Helper()
	var req http.Request
	var reqBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req = *r
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ = strconv.Atoi(p)
	return port, &req, &reqBody
}

func TestProbeSendsOneTokenRequestThroughTheProxy(t *testing.T) {
	port, req, body := fakeProxy(t, 200, `{"type":"message","content":[]}`)
	res := Probe(context.Background(), port, "sk-master", "glm-5.3")
	if res.Kind != ProbeOK {
		t.Fatalf("kind = %q, want ok (%+v)", res.Kind, res)
	}
	if req.URL.Path != "/v1/messages" || req.Method != http.MethodPost {
		t.Errorf("request = %s %s", req.Method, req.URL.Path)
	}
	if req.Header.Get("Authorization") != "Bearer sk-master" {
		t.Errorf("auth header = %q", req.Header.Get("Authorization"))
	}
	if (*body)["model"] != "glm-5.3" || (*body)["max_tokens"] != float64(1) {
		t.Errorf("body = %v", *body)
	}
}

func TestProbeClassifiesUpstreamFailures(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   ProbeKind
	}{
		{"bad key", 401, `{"error":{"message":"litellm.AuthenticationError: Invalid API key","type":"auth_error","code":"401"}}`, ProbeAuth},
		{"forbidden", 403, `{"error":{"message":"Forbidden"}}`, ProbeAuth},
		{"payment", 402, `{"error":{"message":"Payment required"}}`, ProbeBilling},
		// OpenAI-style insufficient_quota arrives as 429; billing must win over
		// rate limiting or an empty account reads as "try again later".
		{"quota as 429", 429, `{"error":{"message":"You exceeded your current quota, please check your plan and billing details"}}`, ProbeBilling},
		{"credit text on 400", 400, `{"error":{"message":"Your credit balance is too low"}}`, ProbeBilling},
		{"no model", 404, `{"error":{"message":"litellm.NotFoundError: model 'glm-9' not found"}}`, ProbeNoModel},
		{"no model text on 400", 400, `{"error":{"message":"The model does not exist or you do not have access to it"}}`, ProbeNoModel},
		{"unreachable", 500, `{"error":{"message":"litellm.APIConnectionError: Connection refused"}}`, ProbeUnreachable},
		{"dns", 500, `{"error":{"message":"litellm.APIConnectionError: nodename nor servname provided, or not known"}}`, ProbeUnreachable},
		{"rate limited", 429, `{"error":{"message":"litellm.RateLimitError: slow down"}}`, ProbeUnsure},
		{"anthropic-shaped body", 401, `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`, ProbeAuth},
		// Anything unrecognised must not block: the check cannot tell a broken
		// route from a probe-specific rejection (e.g. max_tokens too small).
		{"unknown 400", 400, `{"error":{"message":"max_tokens must be at least 16"}}`, ProbeUnsure},
		{"unknown 500", 500, `not json`, ProbeUnsure},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			port, _, _ := fakeProxy(t, c.status, c.body)
			res := Probe(context.Background(), port, "k", "m")
			if res.Kind != c.want {
				t.Errorf("kind = %q, want %q (detail %q)", res.Kind, c.want, res.Detail)
			}
			if res.Status != c.status {
				t.Errorf("status = %d, want %d", res.Status, c.status)
			}
		})
	}
}

// The real LiteLLM proxy's answers, recorded from the pinned runtime against a
// fake upstream (OpenAI- and Ollama-shaped errors), real ollama.com with a bad
// key, and dead endpoints. LiteLLM wraps every ollama_chat failure as
// "APIConnectionError" with HTTP 500, so neither that word nor the status says
// anything about reachability; the provider's own text does.
func TestProbeClassifiesRecordedLiteLLMErrors(t *testing.T) {
	raw, err := os.ReadFile("testdata/litellm-1.83.9-errors.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Cases []struct {
			Name, Note, Body string
			Status           int
			Want             ProbeKind
		}
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) == 0 {
		t.Fatal("no recorded cases")
	}
	for _, c := range fx.Cases {
		t.Run(c.Name, func(t *testing.T) {
			port, _, _ := fakeProxy(t, c.Status, c.Body)
			res := Probe(context.Background(), port, "k", "m")
			if res.Kind != c.Want {
				t.Errorf("%s: kind = %q, want %q (detail %q)", c.Note, res.Kind, c.Want, res.Detail)
			}
			if strings.Contains(res.Detail, "Model Group") {
				t.Errorf("detail keeps LiteLLM's routing suffix: %q", res.Detail)
			}
		})
	}
}

// The model name LiteLLM echoes back ("Received Model Group=<name>") is not
// the provider's verdict: a model called "…-quota" must not read as billing.
func TestProbeIgnoresTheEchoedModelName(t *testing.T) {
	body := `{"error":{"message":"litellm.InternalServerError: InternalServerError: OpenAIException - upstream exploded. Received Model Group=my-quota-credit-model\nAvailable Model Group Fallbacks=None","code":"500"}}`
	port, _, _ := fakeProxy(t, 500, body)
	if res := Probe(context.Background(), port, "k", "my-quota-credit-model"); res.Kind != ProbeUnsure {
		t.Errorf("kind = %q, want unsure (detail %q)", res.Kind, res.Detail)
	}
}

func TestProbeDetailIsTheProviderMessageTrimmed(t *testing.T) {
	port, _, _ := fakeProxy(t, 401, `{"error":{"message":"litellm.AuthenticationError: `+strings.Repeat("x", 2000)+`"}}`)
	res := Probe(context.Background(), port, "k", "m")
	if !strings.HasPrefix(res.Detail, "litellm.AuthenticationError: x") {
		t.Errorf("detail = %q", res.Detail)
	}
	if len(res.Detail) > 400 {
		t.Errorf("detail not trimmed: %d chars", len(res.Detail))
	}
}

func TestProbeTimeoutIsUnsure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	t.Cleanup(srv.Close)
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ := strconv.Atoi(p)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if res := Probe(ctx, port, "k", "m"); res.Kind != ProbeUnsure {
		t.Errorf("kind = %q, want unsure", res.Kind)
	}
}

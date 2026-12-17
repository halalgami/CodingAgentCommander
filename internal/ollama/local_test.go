package ollama

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListModelsMarksRemote(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"models":[{"name":"qwen3:8b"},{"name":"glm-5.3","remote_host":"https://ollama.com:443","remote_model":"glm-5.3"},{"name":"gpt-oss:120b-cloud"},{"name":"kimi:cloud"}]}`)
	}))
	defer s.Close()
	got, err := ListModels(context.Background(), s.URL)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"qwen3:8b": false, "glm-5.3": true, "gpt-oss:120b-cloud": true, "kimi:cloud": true}
	for _, m := range got {
		if m.Remote != want[m.ID] {
			t.Errorf("%s Remote = %v, want %v", m.ID, m.Remote, want[m.ID])
		}
	}
}

func TestShowRemoteAndArch(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		_ = decodeJSON(r, &body)
		switch body.Model {
		case "remote":
			fmt.Fprint(w, `{"capabilities":["tools"],"remote_host":"https://ollama.com:443","remote_model":"x"}`)
		case "phi":
			// The live moondream answer's shape (D-E12): no key/value length.
			fmt.Fprint(w, `{"model_info":{"general.architecture":"phi2","phi2.block_count":24,"phi2.attention.head_count":32,"phi2.attention.head_count_kv":32,"phi2.embedding_length":2048,"phi2.context_length":2048}}`)
		case "hybrid":
			fmt.Fprint(w, `{"model_info":{"general.architecture":"h","h.block_count":4,"h.attention.head_count_kv":[8,0,8,0],"h.attention.key_length":128,"h.attention.value_length":64,"h.context_length":4096}}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer s.Close()
	ctx := context.Background()
	r, err := Show(ctx, s.URL, "remote")
	if err != nil || !r.Remote {
		t.Fatalf("remote: %+v %v", r, err)
	}
	p, _ := Show(ctx, s.URL, "phi")
	if p.Arch == nil || *p.Arch != (Arch{Blocks: 24, KVSum: 24 * 32, KeyLen: 64, ValLen: 64, CtxLen: 2048}) {
		t.Fatalf("phi arch = %+v", p.Arch)
	}
	h, _ := Show(ctx, s.URL, "hybrid")
	if h.Arch == nil || *h.Arch != (Arch{Blocks: 4, KVSum: 16, KeyLen: 128, ValLen: 64, CtxLen: 4096}) {
		t.Fatalf("hybrid arch = %+v", h.Arch)
	}
	if cl, _ := Show(ctx, s.URL, "x:cloud"); !cl.Remote {
		t.Fatal("a :cloud tag must be Remote")
	}
}

func decodeJSON(r *http.Request, v any) error { return json.NewDecoder(r.Body).Decode(v) }

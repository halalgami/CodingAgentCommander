package localollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/ollama"
)

// ErrNotFound: the registry has no such model or tag.
var ErrNotFound = errors.New("not found")

// Sources reads model metadata from the Ollama registry and Hugging Face.
// Only on a user's click: never in the background.
type Sources struct {
	HTTP       *http.Client
	Registry   string // https://registry.ollama.ai
	HF         string // https://huggingface.co
	HFRegistry string // https://hf.co (Ollama's pull endpoint for hf.co/…)
}

// DefaultSources are the real endpoints.
func DefaultSources() Sources {
	return Sources{HTTP: &http.Client{Timeout: 15 * time.Second},
		Registry: "https://registry.ollama.ai", HF: "https://huggingface.co", HFRegistry: "https://hf.co"}
}

const userAgent = "Commander"
const maxJSON = 8 << 20

// Layer is one blob of a model as Ollama will pull it.
type Layer struct {
	Kind   string `json:"kind"` // config | model | projector | other
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
	URL    string `json:"-"` // blob URL, for range reads of the model file
}

// Candidate is a model the user may install.
type Candidate struct {
	Name          string    `json:"name"` // what /api/pull gets
	Source        string    `json:"source"`
	Layers        []Layer   `json:"layers"`
	Pinned        bool      `json:"pinned"` // Layers came from the manifest Ollama will pull
	ContextLength int       `json:"contextLength"`
	License       string    `json:"license"`
	Downloads     int       `json:"downloads"`
	Updated       time.Time `json:"updated"`
	Gated         bool      `json:"gated"`
	Vision        bool      `json:"vision"`
	Split         bool      `json:"split"`
	Arch          *ollama.Arch
}

// Size is the sum of every layer.
func (c Candidate) Size() int64 {
	var n int64
	for _, l := range c.Layers {
		n += l.Size
	}
	return n
}

// ModelURL is where the model file can be range-read for its header.
func (c Candidate) ModelURL() string {
	for _, l := range c.Layers {
		if l.Kind == "model" && l.URL != "" {
			return l.URL
		}
	}
	return ""
}

func (s Sources) get(ctx context.Context, u string, accept string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", u, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxJSON)).Decode(v)
}

const manifestAccept = "application/vnd.docker.distribution.manifest.v2+json"

type manifest struct {
	Config struct {
		Digest string `json:"digest"`
		Size   int64  `json:"size"`
	} `json:"config"`
	Layers []struct {
		MediaType string `json:"mediaType"`
		Digest    string `json:"digest"`
		Size      int64  `json:"size"`
	} `json:"layers"`
}

func (m manifest) layers(blobBase string) []Layer {
	out := []Layer{{Kind: "config", Size: m.Config.Size, Digest: m.Config.Digest}}
	for _, l := range m.Layers {
		kind := "other"
		switch {
		case strings.HasSuffix(l.MediaType, ".model"):
			kind = "model"
		case strings.HasSuffix(l.MediaType, ".projector"):
			kind = "projector"
		}
		out = append(out, Layer{Kind: kind, Size: l.Size, Digest: l.Digest, URL: blobBase + l.Digest})
	}
	return out
}

var libraryName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)?(:[A-Za-z0-9._-]+)?$`)

// LibraryCandidate resolves an exact Ollama library name ("gemma3:4b",
// "user/model:tag") to its manifest. The name is checked before any request.
func (s Sources) LibraryCandidate(ctx context.Context, name string) (Candidate, error) {
	name = strings.TrimSpace(name)
	if !libraryName.MatchString(name) || strings.Contains(name, "..") {
		return Candidate{}, fmt.Errorf("%q isn't an Ollama model name (like gemma3:4b)", name)
	}
	model, tag, ok := strings.Cut(name, ":")
	if !ok {
		tag = "latest"
	}
	repo := model
	if !strings.Contains(repo, "/") {
		repo = "library/" + repo
	}
	var m manifest
	if err := s.get(ctx, s.Registry+"/v2/"+repo+"/manifests/"+tag, manifestAccept, &m); err != nil {
		return Candidate{}, err
	}
	c := Candidate{Name: model + ":" + tag, Source: "library:" + model + ":" + tag, Pinned: true,
		Layers: m.layers(s.Registry + "/v2/" + repo + "/blobs/")}
	for _, l := range c.Layers {
		if l.Kind == "projector" {
			c.Vision = true
		}
	}
	return c, nil
}

// HFRepo is one search result.
type HFRepo struct {
	ID        string    `json:"id"`
	Downloads int       `json:"downloads"`
	Updated   time.Time `json:"updated"`
	Gated     bool      `json:"gated"`
}

type hfModel struct {
	ID           string          `json:"id"`
	Downloads    int             `json:"downloads"`
	LastModified time.Time       `json:"lastModified"`
	Gated        json.RawMessage `json:"gated"` // false, or "auto"/"manual"
	CardData     struct {
		License any `json:"license"`
	} `json:"cardData"`
	GGUF struct {
		ContextLength int `json:"context_length"`
	} `json:"gguf"`
}

func (m hfModel) gated() bool {
	g := strings.TrimSpace(string(m.Gated))
	return g != "" && g != "false" && g != "null"
}

// HFSearch searches Hugging Face for GGUF repos, most downloaded first.
func (s Sources) HFSearch(ctx context.Context, q string, limit int) ([]HFRepo, error) {
	v := url.Values{"search": {q}, "filter": {"gguf"}, "sort": {"downloads"}, "limit": {fmt.Sprint(limit)}}
	var ms []hfModel
	if err := s.get(ctx, s.HF+"/api/models?"+v.Encode(), "", &ms); err != nil {
		return nil, err
	}
	out := make([]HFRepo, 0, len(ms))
	for _, m := range ms {
		out = append(out, HFRepo{ID: m.ID, Downloads: m.Downloads, Updated: m.LastModified, Gated: m.gated()})
	}
	return out, nil
}

var hfRepoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)

// hfRepo normalises "owner/name" or a huggingface.co URL to "owner/name".
func hfRepo(in string) (string, error) {
	in = strings.TrimSpace(in)
	if strings.Contains(in, "://") {
		u, err := url.Parse(in)
		if err != nil || (u.Host != "huggingface.co" && u.Host != "hf.co") || u.RawQuery != "" {
			return "", fmt.Errorf("%q isn't a Hugging Face model link", in)
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) < 2 {
			return "", fmt.Errorf("%q isn't a Hugging Face model link", in)
		}
		in = parts[0] + "/" + parts[1]
	}
	if !hfRepoName.MatchString(in) || strings.Contains(in, "..") {
		return "", fmt.Errorf("%q isn't a Hugging Face repo (owner/name)", in)
	}
	return in, nil
}

var (
	quantRe = regexp.MustCompile(`(?i)[-_.]((?:UD-)?(?:I?Q[0-9][A-Za-z0-9_]*|BF16|F16|F32))(?:-0*\d+-of-0*\d+)?\.gguf$`)
	shardRe = regexp.MustCompile(`-\d{5}-of-\d{5}\.gguf$`)
)

type hfFile struct {
	Type string `json:"type"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// tree lists every file of the repo, following pagination.
func (s Sources) tree(ctx context.Context, repo string) ([]hfFile, error) {
	next := s.HF + "/api/models/" + repo + "/tree/main?recursive=true"
	var all []hfFile
	for page := 0; next != "" && page < 50; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := s.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		var fs []hfFile
		err = json.NewDecoder(io.LimitReader(resp.Body, maxJSON)).Decode(&fs)
		link := resp.Header.Get("Link")
		status := resp.StatusCode
		resp.Body.Close()
		if status == http.StatusNotFound {
			return nil, ErrNotFound
		}
		if status != http.StatusOK || err != nil {
			return nil, fmt.Errorf("list %s: %s %v", repo, http.StatusText(status), err)
		}
		all = append(all, fs...)
		next = nextLink(link)
		if next != "" && !strings.HasPrefix(next, s.HF+"/") {
			return nil, fmt.Errorf("list %s: pagination left %s", repo, s.HF)
		}
	}
	return all, nil
}

var linkRe = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

func nextLink(h string) string {
	if m := linkRe.FindStringSubmatch(h); m != nil {
		return m[1]
	}
	return ""
}

// HFCandidates lists the quantisations of a GGUF repo with their sizes,
// licence and popularity. Layers here come from the file listing; Pin reads
// the manifest Ollama will actually pull before anything is installed.
func (s Sources) HFCandidates(ctx context.Context, in string) ([]Candidate, error) {
	repo, err := hfRepo(in)
	if err != nil {
		return nil, err
	}
	var info hfModel
	if err := s.get(ctx, s.HF+"/api/models/"+repo+"?expand[]=gguf&expand[]=cardData&expand[]=downloads&expand[]=lastModified&expand[]=gated", "", &info); err != nil {
		return nil, err
	}
	files, err := s.tree(ctx, repo)
	if err != nil {
		return nil, err
	}
	license := ""
	switch l := info.CardData.License.(type) {
	case string:
		license = l
	case []any:
		if len(l) > 0 {
			license = fmt.Sprint(l[0])
		}
	}
	var proj int64
	for _, f := range files {
		if base := lastSeg(f.Path); strings.HasPrefix(strings.ToLower(base), "mmproj") && strings.HasSuffix(base, ".gguf") {
			if proj == 0 || f.Size < proj {
				proj = f.Size
			}
		}
	}
	byQuant := map[string]*Candidate{}
	for _, f := range files {
		base := lastSeg(f.Path)
		if f.Type == "directory" || !strings.HasSuffix(strings.ToLower(base), ".gguf") || strings.HasPrefix(strings.ToLower(base), "mmproj") {
			continue
		}
		m := quantRe.FindStringSubmatch(base)
		if m == nil {
			continue
		}
		q := strings.ToUpper(m[1])
		c := byQuant[q]
		if c == nil {
			c = &Candidate{Name: "hf.co/" + repo + ":" + q, Source: "hf:" + repo + ":" + q, License: license,
				Downloads: info.Downloads, Updated: info.LastModified, Gated: info.gated(),
				ContextLength: info.GGUF.ContextLength, Vision: proj > 0}
			if proj > 0 {
				c.Layers = append(c.Layers, Layer{Kind: "projector", Size: proj})
			}
			byQuant[q] = c
		}
		c.Layers = append(c.Layers, Layer{Kind: "model", Size: f.Size,
			URL: s.HF + "/" + repo + "/resolve/main/" + f.Path})
		if shardRe.MatchString(base) {
			c.Split = true
		}
	}
	out := make([]Candidate, 0, len(byQuant))
	for _, c := range byQuant {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size() < out[j].Size() })
	return out, nil
}

func lastSeg(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// Pin replaces an HF candidate's layers with the manifest Ollama will pull
// (config included), keeping the model file URL for header reads. Library
// candidates are pinned already.
func (s Sources) Pin(ctx context.Context, c Candidate) (Candidate, error) {
	if c.Pinned {
		return c, nil
	}
	repo, quant, ok := strings.Cut(strings.TrimPrefix(c.Name, "hf.co/"), ":")
	if !ok {
		return c, fmt.Errorf("can't pin %s", c.Name)
	}
	var m manifest
	if err := s.get(ctx, s.HFRegistry+"/v2/"+repo+"/manifests/"+quant, manifestAccept, &m); err != nil {
		return c, err
	}
	if m.Config.Digest == "" || len(m.Layers) == 0 {
		return c, fmt.Errorf("Hugging Face returned no manifest for %s", c.Name)
	}
	modelURL := c.ModelURL()
	c.Layers = m.layers("")
	for i := range c.Layers {
		c.Layers[i].URL = ""
		if c.Layers[i].Kind == "model" {
			c.Layers[i].URL = modelURL
		}
	}
	c.Vision = false
	for _, l := range c.Layers {
		if l.Kind == "projector" {
			c.Vision = true
		}
	}
	c.Pinned = true
	return c, nil
}

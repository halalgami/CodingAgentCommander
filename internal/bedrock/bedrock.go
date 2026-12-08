// Package bedrock discovers the text-generation models an AWS account can invoke
// on Amazon Bedrock, so the catalog can be populated without hand-typing model
// IDs. It is read-only: it calls ListFoundationModels + ListInferenceProfiles.
package bedrock

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awsbedrock "github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrock/types"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

// Model is one discovered, invokable Bedrock model ready to add to the catalog.
type Model struct {
	ID           string `json:"id"`           // catalog id (slug)
	Label        string `json:"label"`        // human label
	Upstream     string `json:"upstream"`     // "bedrock/<model-or-profile-id>"
	Region       string `json:"region"`       // region discovery ran against
	Anthropic    bool   `json:"anthropic"`    // Claude family — the strong coding agents
	AgentCapable bool   `json:"agentCapable"` // supports tool use — required by Claude Code
	// Limits from config.KnownBedrockLimits (AWS model cards); zero = unknown.
	MaxInputTokens  int `json:"maxInputTokens"`
	MaxOutputTokens int `json:"maxOutputTokens"`
	// Vision: the model accepts image input (ListFoundationModels inputModalities).
	Vision bool `json:"vision"`
}

// enrich adds limits and image support to a discovered row.
func enrich(m Model, s types.FoundationModelSummary) Model {
	m.MaxInputTokens, m.MaxOutputTokens, _ = config.KnownBedrockLimits(m.Upstream)
	for _, im := range s.InputModalities {
		if im == types.ModelModalityImage {
			m.Vision = true
		}
	}
	return m
}

// agentFamilies are model-id fragments of families that support tool use via
// the Bedrock Converse API (per AWS "supported models and features"). Claude
// Code is agentic — models outside this list launch but fail on the first tool
// call. The AWS API doesn't expose tool-use capability, hence a curated list;
// unknown/new families default to false (hidden, not discoverable).
var agentFamilies = []string{
	"anthropic.claude", "amazon.nova", "cohere.command-r",
	"meta.llama3-1", "meta.llama3-2", "meta.llama3-3", "meta.llama4",
	"mistral.mistral-large", "mistral.mistral-small", "mistral.pixtral",
	"ai21.jamba-1-5", "writer.palmyra", "qwen.qwen3", "openai.gpt-oss",
	// Ergo: client-side tool use listed on its model card; a Converse tool
	// call/result round trip was verified against us.amazon.ergo-1.0.
	"amazon.ergo",
}

func agentCapable(baseID string) bool {
	id := strings.ToLower(baseID)
	for _, f := range agentFamilies {
		if strings.Contains(id, f) {
			return true
		}
	}
	return false
}

// knownGeos are the cross-region inference-profile prefixes (e.g. "us." in
// "us.anthropic.claude-..."); stripping one yields the base foundation-model id.
// "global" is listed so global profiles map back to their base model too;
// whether they are offered is decided by the scope (see pickProfiles).
var knownGeos = []string{"us-gov", "us", "eu", "apac", "global"}

// Discovery scopes: which cross-region inference profiles to offer.
const (
	// ScopeGeo offers geographic profiles only (us., eu., apac., us-gov.),
	// which keep requests inside the source Region's geography. The default.
	ScopeGeo = "geo"
	// ScopeGlobal prefers global. profiles, which may route a request to any
	// commercial Region. A model with no global profile falls back to its geo
	// profile — that is stricter, never looser, than what was asked for.
	ScopeGlobal = "global"
)

// ListModels returns the text-generation models the given credentials can invoke
// in region. Cross-region inference profiles (the ids you actually want as
// upstream) are preferred, chosen by scope (ScopeGeo or ScopeGlobal; anything
// else is treated as ScopeGeo); on-demand foundation models not covered by a
// profile are included too. Claude-family models are flagged and sorted first.
func ListModels(ctx context.Context, accessKey, secret, sessionToken, region, scope string) ([]Model, error) {
	if accessKey == "" || secret == "" {
		return nil, fmt.Errorf("AWS access key and secret must be set in Providers first")
	}
	if region == "" {
		region = "us-east-1"
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	cfg := aws.Config{
		Region:      region,
		Credentials: credentials.NewStaticCredentialsProvider(accessKey, secret, sessionToken),
	}
	c := awsbedrock.NewFromConfig(cfg)

	fm, err := c.ListFoundationModels(ctx, &awsbedrock.ListFoundationModelsInput{
		ByOutputModality: types.ModelModalityText,
	})
	if err != nil {
		return nil, fmt.Errorf("list foundation models (check creds/region and bedrock:ListFoundationModels perm): %w", err)
	}
	idToModel := map[string]types.FoundationModelSummary{}
	for _, s := range fm.ModelSummaries {
		idToModel[aws.ToString(s.ModelId)] = s
	}

	var out []Model
	covered := map[string]bool{} // base model ids exposed via a profile

	// Prefer system-defined inference profiles (cross-region).
	if pf, perr := c.ListInferenceProfiles(ctx, &awsbedrock.ListInferenceProfilesInput{
		TypeEquals: types.InferenceProfileTypeSystemDefined,
	}); perr == nil {
		var ids []string
		for _, p := range pf.InferenceProfileSummaries {
			ids = append(ids, aws.ToString(p.InferenceProfileId))
		}
		for baseID, pid := range pickProfiles(ids, scope) {
			base, ok := idToModel[baseID]
			if !ok {
				continue // profile's base model isn't a text model in this region
			}
			if !agentCapable(baseID) {
				continue // Claude Code is agentic; tool-less models just fail on first tool call
			}
			covered[baseID] = true
			anth := isAnthropic(base)
			out = append(out, enrich(Model{
				ID:        slug(pid),
				Label:     label(base) + " · " + profileLabel(pid),
				Upstream:  upstreamFor(pid, anth),
				Region:    region,
				Anthropic: anth,
				// true: the `continue` above already filtered to agentCapable models.
				AgentCapable: true,
			}, base))
		}
	}

	// On-demand foundation models not already covered by a profile.
	for _, s := range fm.ModelSummaries {
		if covered[aws.ToString(s.ModelId)] || !onDemand(s) || !agentCapable(aws.ToString(s.ModelId)) {
			continue
		}
		id := aws.ToString(s.ModelId)
		anth := isAnthropic(s)
		out = append(out, enrich(Model{
			ID:        slug(id),
			Label:     label(s),
			Upstream:  upstreamFor(id, anth),
			Region:    region,
			Anthropic: anth,
			// true: the `continue` above already filtered to agentCapable models.
			AgentCapable: true,
		}, s))
	}

	// Claude first (strongest coding agents), then other tool-capable models,
	// each alphabetical.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Anthropic != out[j].Anthropic {
			return out[i].Anthropic
		}
		return out[i].Label < out[j].Label
	})
	return out, nil
}

// pickProfiles chooses one inference profile per base model from profileIDs,
// keyed by base model id. ScopeGeo offers geo profiles only and never a global
// one; ScopeGlobal prefers the global profile and falls back to geo. Any other
// scope value is treated as ScopeGeo.
func pickProfiles(profileIDs []string, scope string) map[string]string {
	geo := map[string]string{}
	glob := map[string]string{}
	for _, pid := range profileIDs {
		base := baseModelID(pid)
		if base == pid {
			continue // no known geo prefix: not a cross-region profile we understand
		}
		if strings.HasPrefix(pid, "global.") {
			glob[base] = pid
		} else if _, seen := geo[base]; !seen {
			geo[base] = pid
		}
	}
	out := map[string]string{}
	for base, pid := range geo {
		out[base] = pid
	}
	if scope == ScopeGlobal {
		for base, pid := range glob {
			out[base] = pid
		}
	}
	return out
}

// upstreamFor builds the LiteLLM model string for a Bedrock model or profile id.
// Non-Anthropic models are pinned to the Converse route: LiteLLM sends models it
// doesn't recognise to InvokeModel with a Hugging Face chat template, which
// crashes on Claude Code's block-list message content ("expected str instance,
// list found"). Anthropic models keep LiteLLM's own route, which their thinking
// handling depends on.
func upstreamFor(id string, anthropic bool) string {
	if anthropic {
		return "bedrock/" + id
	}
	return "bedrock/converse/" + id
}

// profileLabel names a cross-region profile's scope for the discovery list.
func profileLabel(profileID string) string {
	switch prefix, _, _ := strings.Cut(profileID, "."); prefix {
	case "global":
		return "Global"
	case "us":
		return "US"
	case "us-gov":
		return "US GovCloud"
	case "eu":
		return "EU"
	case "apac":
		return "APAC"
	default:
		return "cross-region"
	}
}

// BaseModelID is baseModelID for other packages: the foundation-model id behind
// a cross-region profile id ("us.amazon.ergo-1.0" -> "amazon.ergo-1.0").
func BaseModelID(profileID string) string { return baseModelID(profileID) }

// baseModelID strips a cross-region geo prefix ("us.", "eu.", …) from a profile
// id to recover the underlying foundation-model id.
func baseModelID(profileID string) string {
	for _, g := range knownGeos {
		if rest, ok := strings.CutPrefix(profileID, g+"."); ok {
			return rest
		}
	}
	return profileID
}

func onDemand(s types.FoundationModelSummary) bool {
	for _, it := range s.InferenceTypesSupported {
		if it == types.InferenceTypeOnDemand {
			return true
		}
	}
	return false
}

func isAnthropic(s types.FoundationModelSummary) bool {
	return strings.EqualFold(aws.ToString(s.ProviderName), "Anthropic") ||
		strings.Contains(aws.ToString(s.ModelId), "anthropic")
}

func label(s types.FoundationModelSummary) string {
	p, n := aws.ToString(s.ProviderName), aws.ToString(s.ModelName)
	switch {
	case p != "" && n != "":
		return "Bedrock · " + p + " " + n
	case n != "":
		return "Bedrock · " + n
	default:
		return "Bedrock · " + aws.ToString(s.ModelId)
	}
}

// slug turns a model/profile id into a catalog id safe for tmux/env use.
func slug(id string) string {
	r := strings.NewReplacer(".", "-", ":", "-", "/", "-", " ", "-")
	s := "bedrock-" + strings.Trim(r.Replace(id), "-")
	return strings.ToLower(s)
}

package router

import "github.com/halalgami/CodingAgentCommander/internal/config"

// EffortMapEnv names the env var carrying the JSON effort map for the
// strip_thinking hook: {model_name: EffortEntry}. The mapping logic lives here,
// in tested Go; the hook only looks values up.
const EffortMapEnv = "COMMANDER_EFFORT_MAP"

// claudeEffortLevels are the levels Claude Code sends in output_config.effort.
var claudeEffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// EffortEntry tells the hook how to express Claude Code's effort for one model.
type EffortEntry struct {
	// Style is a config.EffortStyle value.
	Style string `json:"style"`
	// Levels maps each Claude Code level, plus "default" (used when Claude
	// Code sends none or an unknown one), to the value sent upstream.
	Levels map[string]any `json:"levels"`
	// MinOutput, when set, is the floor the hook raises max_tokens to.
	MinOutput int `json:"min_output,omitempty"`
	// Off is the value that turns reasoning down as far as it goes, for
	// sessions whose profile says "Reasoning: off" (ollama-think only).
	// HasOff is false when there is nothing to send: the config pin applies.
	Off    any  `json:"off,omitempty"`
	HasOff bool `json:"hasOff,omitempty"`
}

// ollamaOffValue is the `think` value that turns an Ollama model's reasoning
// down as far as it goes: false where the model publishes "off", else its
// lowest published level. Probed 2026-12-04 (B-E8): false is honoured where
// published (glm-5.2 30 output tokens vs 483+ at "low") and ignored where not
// (glm-5.3, gpt-oss think at the same cost as "low"). ok is false when there
// is nothing to send (only "on", or no recognised level).
func ollamaOffValue(levels []string) (any, bool) {
	rank := map[string]int{}
	for i, l := range claudeEffortLevels {
		rank[l] = i
	}
	lowest, found := "", false
	for _, l := range levels {
		if l == "off" {
			return false, true
		}
		if r, ok := rank[l]; ok && (!found || r < rank[lowest]) {
			lowest, found = l, true
		}
	}
	if !found {
		return nil, false
	}
	return lowest, true
}

// ollamaFollow maps Claude Code's levels onto a model's published levels (spec
// §6.3): each level goes to the highest published level at or below it, else
// the lowest; "default" is the mapping of medium. Models that publish only
// on/off map every level to true. ok is false when nothing usable is published.
func ollamaFollow(levels []string) (map[string]any, bool) {
	rank := map[string]int{}
	for i, l := range claudeEffortLevels {
		rank[l] = i
	}
	var pub []string
	on := false
	for _, l := range levels {
		if _, ok := rank[l]; ok {
			pub = append(pub, l)
		} else if l == "on" {
			on = true
		}
	}
	out := map[string]any{}
	if len(pub) == 0 {
		if !on {
			return nil, false
		}
		for _, l := range claudeEffortLevels {
			out[l] = true
		}
		out["default"] = true
		return out, true
	}
	lowest := pub[0]
	for _, p := range pub {
		if rank[p] < rank[lowest] {
			lowest = p
		}
	}
	for _, l := range claudeEffortLevels {
		best, found := "", false
		for _, p := range pub {
			if rank[p] <= rank[l] && (!found || rank[p] > rank[best]) {
				best, found = p, true
			}
		}
		if !found {
			best = lowest
		}
		out[l] = best
	}
	out["default"] = out["medium"]
	return out, true
}

// ergoMinOutput is AWS's documented floor: "Set an output limit of at least
// 8,192 tokens. Amazon Ergo-1.0 uses some of that limit for reasoning before it
// answers." Below it a reply can come back as reasoning only.
const ergoMinOutput = 8192

// EffortMap returns the effort entries for the routed models in models, keyed
// by catalog id. Models with no effort style are absent, so the hook strips
// their effort and thinking exactly as before. Whether an Ollama session
// follows effort or turns reasoning off is decided per request by the hook,
// from the session's profile.
func EffortMap(models []config.Model) map[string]EffortEntry {
	out := map[string]EffortEntry{}
	for _, m := range models {
		if !m.IsRouted() {
			continue
		}
		switch m.EffortStyle() {
		case config.EffortReasoningObject:
			// Ergo publishes exactly Claude Code's five levels; AWS's examples
			// use medium.
			lv := map[string]any{"default": "medium"}
			for _, l := range claudeEffortLevels {
				lv[l] = l
			}
			out[m.ID] = EffortEntry{Style: string(config.EffortReasoningObject), Levels: lv, MinOutput: ergoMinOutput}
		case config.EffortReasoningEffortField:
			// gpt-oss documents low, medium, high: higher Claude levels cap at high.
			out[m.ID] = EffortEntry{Style: string(config.EffortReasoningEffortField), Levels: map[string]any{
				"low": "low", "medium": "medium", "high": "high", "xhigh": "high", "max": "high", "default": "medium",
			}}
		case config.EffortOllamaThink:
			// Levels is the "follow effort" mapping; Off is used when the
			// session's profile turns reasoning off (the default).
			follow, okF := ollamaFollow(m.ThinkingLevels)
			off, okO := ollamaOffValue(m.ThinkingLevels)
			if !okF && !okO {
				continue // nothing to send: the config's think:false pin applies
			}
			e := EffortEntry{Style: string(config.EffortOllamaThink), Levels: follow}
			if okO {
				e.Off, e.HasOff = off, true
			}
			out[m.ID] = e
		}
	}
	return out
}

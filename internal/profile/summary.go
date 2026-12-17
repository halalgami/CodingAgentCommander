package profile

import (
	"strings"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

// ProviderName is a provider's display name.
func ProviderName(p string) string {
	switch p {
	case config.ProviderOllama:
		return "Ollama Cloud"
	case config.ProviderBedrock:
		return "AWS Bedrock"
	case config.ProviderOpencodeGo:
		return "OpenCode Go"
	case config.ProviderAnthropic:
		return "Anthropic"
	case config.HelperLocal, config.ProviderOllamaLocal:
		return "this Mac"
	}
	return p
}

// HelperWhere says where a helper model runs, for provenance and summaries.
func HelperWhere(provider string) string {
	if provider == config.ProviderBedrock {
		return "AWS"
	}
	return ProviderName(provider)
}

// Summary is "What this profile does" for one session model: what leaves the
// Mac and to whom, what stays local, what it costs, what still needs setup.
func Summary(e Effective) []string {
	var lines []string
	if !e.Profile.AWSGuard {
		lines = append(lines, "AWS guard is off: Bedrock sessions may send images and searches outside AWS.")
	}
	var leaves, costs []string

	switch {
	case e.Helper != nil:
		where := HelperWhere(e.Helper.Provider)
		which := "images with little text"
		if !e.OnlyLowText || e.ImageText != config.WhereMac {
			which = "every image"
		}
		prefix := "Images: "
		if e.ImageText == config.WhereMac {
			prefix += "text read on this Mac; "
		}
		lines = append(lines, prefix+which+" described by "+e.Helper.Label+" ("+where+").")
		if e.Helper.Provider != config.ProviderOllamaLocal {
			leaves = append(leaves, "images to "+where)
		}
		if e.Helper.Provider == config.ProviderOllama {
			costs = append(costs, "Ollama quota")
		} else if e.Helper.Provider == config.ProviderBedrock {
			costs = append(costs, "Bedrock tokens")
		}
	case e.ImageText == config.WhereMac:
		lines = append(lines, "Images: text read on this Mac only; image description is "+e.HelperBlocked+".")
	default:
		lines = append(lines, "Images: not read (off).")
	}

	if e.PDF == config.WhereMac {
		lines = append(lines, "PDFs: text extracted on this Mac.")
	} else {
		lines = append(lines, "PDFs: not read (off).")
	}

	switch e.Search {
	case config.SearchOllama:
		lines = append(lines, "Web search: Ollama web search (queries go to ollama.com).")
		leaves = append(leaves, "search queries to ollama.com")
		costs = append(costs, "Ollama web search allowance")
	case config.SearchAgentCore:
		lines = append(lines, "Web search: AWS AgentCore (queries stay in AWS; $7 per 1,000 searches).")
		leaves = append(leaves, "search queries to AWS")
		costs = append(costs, "AgentCore searches")
	default:
		if e.SearchBlocked == BlockedGuard {
			lines = append(lines, "Web search: blocked by the AWS guard.")
		} else {
			lines = append(lines, "Web search: off.")
		}
	}

	if e.Reasoning == config.ReasoningFollow {
		lines = append(lines, "Reasoning: follows Claude Code's effort.")
	} else {
		lines = append(lines, "Reasoning: off for Ollama models (saves quota).")
	}

	if len(leaves) == 0 {
		lines = append(lines, "Leaves this Mac: nothing beyond the session's own model.")
	} else {
		lines = append(lines, "Leaves this Mac: "+strings.Join(leaves, ", ")+".")
	}
	if len(costs) > 0 {
		lines = append(lines, "Costs: "+strings.Join(costs, ", ")+".")
	}
	if e.HelperBlocked == BlockedSetup {
		lines = append(lines, "Needs setup: an image model on "+ProviderName(e.Profile.ImageHelper.Provider)+".")
	}
	return lines
}

// Mismatch is a non-blocking launch warning: the profile keeps work in AWS
// (guard on, and a Bedrock helper or AgentCore search) but the session model
// runs elsewhere. Empty when there is no mismatch.
func Mismatch(e Effective) string {
	p := applyOverride(e.Profile, e.Model.ID)
	awsMinded := p.ImageHelper.Provider == config.ProviderBedrock || p.Search == config.SearchAgentCore
	if !p.AWSGuard || !awsMinded || e.Model.Provider == config.ProviderBedrock || e.Model.Provider == config.ProviderAnthropic {
		return ""
	}
	return "This profile keeps work in AWS, but " + e.Model.Label + " runs on " + ProviderName(e.Model.Provider) + "."
}

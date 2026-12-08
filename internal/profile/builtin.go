package profile

import "github.com/halalgami/CodingAgentCommander/internal/config"

// DefaultID is the profile used when neither the folder nor the config names
// one that exists.
const DefaultID = "ollama-first"

// BuiltIns are the read-only profiles every user has (spec §6.4). All three
// read text in images and PDFs on this Mac and keep the AWS guard on.
func BuiltIns() []config.Profile {
	base := config.Profile{
		ImageText: config.WhereMac, PDF: config.WhereMac, HelperOnlyLowText: true,
		Reasoning: config.ReasoningOff, AWSGuard: true,
	}
	ollama := base
	ollama.ID, ollama.Name = "ollama-first", "Ollama Cloud first"
	ollama.ImageHelper = config.Helper{Provider: config.ProviderOllama}
	ollama.Search = config.SearchOllama

	aws := base
	aws.ID, aws.Name = "aws-only", "AWS only"
	aws.ImageHelper = config.Helper{Provider: config.ProviderBedrock}
	aws.Search = config.SearchAgentCore

	private := base
	private.ID, private.Name = "private", "Private (this Mac)"
	private.ImageHelper = config.Helper{Provider: config.HelperLocal}
	private.Search = config.SearchOff
	return []config.Profile{ollama, aws, private}
}

// IsBuiltIn reports whether id names a built-in profile.
func IsBuiltIn(id string) bool {
	for _, p := range BuiltIns() {
		if p.ID == id {
			return true
		}
	}
	return false
}

// All is the built-ins followed by the user's profiles.
func All(cfg config.Config) []config.Profile {
	return append(BuiltIns(), cfg.Profiles...)
}

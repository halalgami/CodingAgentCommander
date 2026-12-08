package config

// Profile types. A profile decides where a routed session's extra work runs:
// text in images, image descriptions, PDF text, web search and Ollama
// reasoning. The logic (built-ins, the AWS guard, summaries) lives in
// internal/profile; only the stored shape lives here, so Config can hold it.

// Where says whether a job runs on this Mac or is off.
type Where string

const (
	WhereMac Where = "mac"
	WhereOff Where = "off"
)

// Web search backends.
const (
	SearchOllama    = "ollama"
	SearchAgentCore = "agentcore"
	SearchOff       = "off"
)

// Reasoning modes for Ollama models.
const (
	ReasoningOff    = "off"
	ReasoningFollow = "follow"
)

// HelperLocal is a model on this Mac (phase D). Until then it needs setup.
const HelperLocal = "local"

// Helper names the model that describes images. An empty Provider means off;
// an empty Model means "the best available model of that provider".
type Helper struct {
	Provider string `toml:"provider,omitempty" json:"provider"`
	Model    string `toml:"model,omitempty" json:"model"`
}

// Profile is one stored profile. Built-ins are not stored.
type Profile struct {
	ID                string     `toml:"id" json:"id"`
	Name              string     `toml:"name" json:"name"`
	ImageText         Where      `toml:"image_text" json:"imageText"`
	ImageHelper       Helper     `toml:"image_helper" json:"imageHelper"`
	HelperOnlyLowText bool       `toml:"helper_only_low_text" json:"helperOnlyLowText"`
	PDF               Where      `toml:"pdf" json:"pdf"`
	Search            string     `toml:"search" json:"search"`
	Reasoning         string     `toml:"reasoning" json:"reasoning"`
	AWSGuard          bool       `toml:"aws_guard" json:"awsGuard"`
	Overrides         []Override `toml:"overrides,omitempty" json:"overrides"`
}

// Override changes some of a profile's fields for one catalog model. A nil
// field keeps the profile's value.
type Override struct {
	Model             string  `toml:"model" json:"model"`
	ImageText         *Where  `toml:"image_text,omitempty" json:"imageText,omitempty"`
	ImageHelper       *Helper `toml:"image_helper,omitempty" json:"imageHelper,omitempty"`
	HelperOnlyLowText *bool   `toml:"helper_only_low_text,omitempty" json:"helperOnlyLowText,omitempty"`
	PDF               *Where  `toml:"pdf,omitempty" json:"pdf,omitempty"`
	Search            *string `toml:"search,omitempty" json:"search,omitempty"`
	Reasoning         *string `toml:"reasoning,omitempty" json:"reasoning,omitempty"`
}

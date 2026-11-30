package main

import (
	"path"
	"strings"
)

// Document types the docs library groups by. The strings are the wire values
// of DocEntry.Type.
const (
	DocTypeSpec  = "spec"
	DocTypePlan  = "plan"
	DocTypeState = "state"
	DocTypeAgent = "agent"
	DocTypeGuide = "guide"
	DocTypeData  = "data"
	DocTypeOther = "other"
)

func hasSeg(segs []string, names ...string) bool {
	for _, s := range segs {
		for _, n := range names {
			if s == n {
				return true
			}
		}
	}
	return false
}

// docType classifies a forward-slashed project-relative path. First matching
// rule wins; matching is case-insensitive.
func docType(rel string) string {
	lower := strings.ToLower(rel)
	segs := strings.Split(lower, "/")
	base := segs[len(segs)-1]
	dirs := segs[:len(segs)-1]
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	isMD := ext == ".md" || ext == ".markdown"

	switch {
	case hasSeg(dirs, "specs", "rfc", "adr"),
		strings.HasSuffix(base, "-design.md"), strings.HasSuffix(base, "-spec.md"):
		return DocTypeSpec
	case hasSeg(dirs, "plans"), strings.HasSuffix(base, "-plan.md"):
		return DocTypePlan
	case stem == "project_state" || stem == "status" || stem == "roadmap" ||
		stem == "todo" || stem == "changelog":
		return DocTypeState
	case base == "claude.md" || base == "agents.md" || base == "gemini.md",
		hasSeg(dirs, ".claude"):
		return DocTypeAgent
	case stem == "readme" || stem == "contributing",
		isMD && (len(dirs) == 0 || hasSeg(dirs, "docs")):
		return DocTypeGuide
	}
	switch ext {
	case ".json", ".yaml", ".yml", ".toml", ".csv":
		return DocTypeData
	}
	return DocTypeOther
}

package main

import "testing"

func TestDocType(t *testing.T) {
	cases := map[string]string{
		"docs/superpowers/specs/2026-11-30-x-design.md": DocTypeSpec,
		"rfc/0001.md":                            DocTypeSpec,
		"adr/7.md":                               DocTypeSpec,
		"notes/foo-design.md":                    DocTypeSpec,
		"x-spec.md":                              DocTypeSpec,
		"docs/superpowers/plans/2026-11-30-x.md": DocTypePlan,
		"foo-plan.md":                            DocTypePlan,
		"docs/PROJECT_STATE.md":                  DocTypeState,
		"CHANGELOG.md":                           DocTypeState,
		"ROADMAP.md":                             DocTypeState,
		"TODO.txt":                               DocTypeState,
		"STATUS.md":                              DocTypeState,
		"CLAUDE.md":                              DocTypeAgent,
		"sub/AGENTS.md":                          DocTypeAgent,
		"GEMINI.md":                              DocTypeAgent,
		".claude/commands/x.md":                  DocTypeAgent,
		"README.md":                              DocTypeGuide,
		"CONTRIBUTING.md":                        DocTypeGuide,
		"docs/RUN_GUI.md":                        DocTypeGuide,
		"PRODUCT.md":                             DocTypeGuide,
		"deep/nested/notes.md":                   DocTypeOther,
		"config.toml":                            DocTypeData,
		"a/b.json":                               DocTypeData,
		"x.csv":                                  DocTypeData,
		"x.yml":                                  DocTypeData,
		"run.log":                                DocTypeOther,
		"notes.txt":                              DocTypeOther,
		"DOCS/SPECS/A.MD":                        DocTypeSpec,
		"Claude.MD":                              DocTypeAgent,
	}
	for rel, want := range cases {
		if got := docType(rel); got != want {
			t.Errorf("docType(%q) = %q, want %q", rel, got, want)
		}
	}
}

func TestStatDocsSetsType(t *testing.T) {
	root := t.TempDir()
	writeDoc(t, root+"/CLAUDE.md", "# c")
	entries := statDocs(root, []string{"CLAUDE.md"})
	if len(entries) != 1 || entries[0].Type != "agent" {
		t.Fatalf("got %+v", entries)
	}
}

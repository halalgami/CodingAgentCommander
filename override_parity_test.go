package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// overrideDir holds the copies this test compares against. The export deletes
// it — the tooling is not published — so in the exported tree there is nothing
// to compare and the invariant is vacuous.
const overrideDir = "scripts/_public-overrides"

// skipIfExported distinguishes "this is the published tree" from "the file is
// missing", which are the same os.Stat error but opposite meanings. Skipping on
// the absence of the whole directory is safe; skipping on a missing FILE would
// hide exactly the drift this test exists to catch.
func skipIfExported(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(overrideDir); os.IsNotExist(err) {
		t.Skip("running inside the exported tree, where the override copies are not published")
	}
}

// app.go, app_test.go, App.svelte and prefsData.js were overridden until the
// sidebar companion was published (spec 2026-09-07 §7): the overrides existed
// only to cut companion code out of shared files. That code has since been
// lifted into overlay-only files the export deletes wholesale, so these four
// carry nothing private and are published verbatim — no override, and the
// parity tests that guarded them were deleted with them. Four fewer files that
// can silently drift.

// The public CI cannot run the export tripwire: the export deliberately does
// not publish its own tooling (export-public.sh deletes itself on the way
// out), so a ci.yml carrying that job fails on every commit to the mirror. It
// did exactly that for four consecutive syncs before the override existed.
//
// Both halves are asserted, because either one alone rots quietly: the private
// file must KEEP the job (it is the leak guard) and the override must NOT have
// it (it cannot work there).
func TestOverrideCIDropsTheExportTripwire(t *testing.T) {
	skipIfExported(t)
	rel := filepath.Join(".github", "workflows", "ci.yml")
	priv, err := os.ReadFile(rel)
	if err != nil {
		t.Fatal(err)
	}
	over, err := os.ReadFile(filepath.Join(overrideDir, rel))
	if err != nil {
		t.Fatalf("no public ci.yml override: %v -- the mirror's CI will run a job whose script the export deletes", err)
	}
	if !strings.Contains(string(priv), "export-tripwire") {
		t.Error("the private ci.yml no longer runs the export tripwire, which is the leak guard")
	}
	if strings.Contains(string(over), "export-tripwire") ||
		strings.Contains(string(over), "export-public.sh") {
		t.Error("the public ci.yml override references the export tooling, which is not published")
	}
	// A job must survive, or the override is a CI file that tests nothing.
	if !strings.Contains(string(over), "runs-on:") {
		t.Error("the public ci.yml override has no jobs left")
	}
}

// SettingsDrawer.svelte and stores.svelte.js used to have whole-file public
// copies in the override directory. Hand-kept copies of busy files drift: the
// store copy fell ~78 lines behind and broke the exported build once, and the
// drawer copy silently lost the Rooms and Motion loops sections. They are now
// published from the private file itself, with the overlay-only lines fenced
// by "@overlay:begin" / "@overlay:end" marker lines that export-public.sh
// strips (awk, step 3). stripOverlay is the same rule in Go, so these tests
// check what the mirror will actually receive.

// stripOverlay drops every line from one containing "@overlay:begin" through
// the next one containing "@overlay:end", inclusive. Nested, stray or
// unclosed markers are errors: the export aborts on them rather than guess.
func stripOverlay(src string) (string, error) {
	var out []string
	in := false
	for i, line := range strings.Split(src, "\n") {
		switch {
		case strings.Contains(line, "@overlay:begin"):
			if in {
				return "", fmt.Errorf("line %d: nested @overlay:begin", i+1)
			}
			in = true
		case strings.Contains(line, "@overlay:end"):
			if !in {
				return "", fmt.Errorf("line %d: stray @overlay:end", i+1)
			}
			in = false
		case !in:
			out = append(out, line)
		}
	}
	if in {
		return "", fmt.Errorf("unclosed @overlay:begin")
	}
	return strings.Join(out, "\n"), nil
}

func TestStripOverlay(t *testing.T) {
	got, err := stripOverlay("a\n// @overlay:begin\nb\n// @overlay:end\nc")
	if err != nil || got != "a\nc" {
		t.Errorf("strip = %q, %v", got, err)
	}
	for _, bad := range []string{
		"@overlay:begin\n@overlay:begin\n@overlay:end",
		"a\n@overlay:end",
		"@overlay:begin\na",
	} {
		if _, err := stripOverlay(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

// overlayStripped reads a private file that must carry markers and returns
// what the export publishes for it.
func overlayStripped(t *testing.T, rel string) (priv, pub string) {
	t.Helper()
	b, err := os.ReadFile(rel)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "@overlay:begin") {
		t.Fatalf("%s has no @overlay markers -- the export would publish its overlay code", rel)
	}
	if _, err := os.Stat(filepath.Join(overrideDir, rel)); err == nil {
		t.Errorf("%s/%s exists: a whole-file copy would replace the marker-stripped file", overrideDir, rel)
	}
	pub, err = stripOverlay(string(b))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b), pub
}

func assertKeepDrop(t *testing.T, rel, priv, pub string, keep, drop []string) {
	t.Helper()
	for _, m := range keep {
		if !strings.Contains(pub, m) {
			t.Errorf("%s: the public build loses %q", rel, m)
		}
	}
	for _, m := range drop {
		if !strings.Contains(priv, m) {
			t.Errorf("%s no longer has %q -- this test is guarding something that moved", rel, m)
		}
		if strings.Contains(pub, m) {
			t.Errorf("%s: %q is outside the @overlay markers and would be published", rel, m)
		}
	}
}

// The public build keeps the Companion tab (sidebar kind, pack controls,
// motion loops) and drops the avatar option and the avatar-only controls,
// which call bindings it does not have.
func TestSettingsDrawerStripsToPublic(t *testing.T) {
	skipIfExported(t)
	rel := filepath.Join("frontend", "src", "lib", "components", "SettingsDrawer.svelte")
	priv, pub := overlayStripped(t, rel)
	assertKeepDrop(t, rel, priv, pub,
		[]string{
			`testid="companion-kind-select"`, `value: "panel"`, `value: "off"`,
			"<PackPicker />", "<MotionLoops />", `data-testid="settings-machines"`, "companionSetKind",
		},
		[]string{
			`value: "avatar"`, `data-testid="companion-size"`, `data-testid="companion-opacity"`,
			`data-testid="companion-jiggle-hair"`, `data-testid="companion-pick-model"`,
			`data-testid="companion-reset-pos"`, "companionSetSize", "companionPickModel", "(bundled)", // the model label; its name is leak-gate vocabulary
		})
}

// Five bindings exist only in the private build and are imported by name; a
// missing named import is a build failure, not a silent absence.
func TestStoreStripsToPublic(t *testing.T) {
	skipIfExported(t)
	rel := filepath.Join("frontend", "src", "lib", "stores.svelte.js")
	priv, pub := overlayStripped(t, rel)
	assertKeepDrop(t, rel, priv, pub,
		[]string{
			"companionSetKind", "companionLoadPack", "companionPickPack", "companionClearPack",
			"companionPack", "openSettings", "SETTINGS_TABS",
			"opencode-go", "bedrock", "ollama-cloud",
		},
		[]string{
			"SetCompanionSize", "SetCompanionOpacity", "SetCompanionJiggle",
			"ResetCompanionPos", "PickCompanionModel", "companionSetSize", "companionPickModel",
			`import { trailing }`,
		})
}

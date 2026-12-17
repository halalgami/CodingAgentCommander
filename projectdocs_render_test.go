package main

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the .golden.html files")

func goldenCheck(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "docs", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v (run `go test -run TestRenderDoc -update` to create it, then READ it)", path, err)
	}
	if got != string(want) {
		t.Errorf("%s does not match. got:\n%s", path, got)
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "docs", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The whole rendered surface, pinned. A golden file is what catches an
// upstream renderer changing its output from under us.
func TestRenderDocMarkdownGolden(t *testing.T) {
	got := renderDoc("kitchen-sink.md", fixture(t, "kitchen-sink.md"))
	if got.Kind != "markdown" {
		t.Errorf("kind = %q, want markdown", got.Kind)
	}
	goldenCheck(t, "kitchen-sink.golden.html", got.HTML)
}

// The assertions that matter most, stated separately from the golden so they
// survive a golden being regenerated carelessly.
func TestRenderDocDropsEverythingDangerous(t *testing.T) {
	html := renderDoc("kitchen-sink.md", fixture(t, "kitchen-sink.md")).HTML
	low := strings.ToLower(html)
	for _, forbidden := range []string{"<script", "onerror", "javascript:", "<img", "href=", " src=", " style="} {
		if strings.Contains(low, forbidden) {
			t.Errorf("rendered HTML contains %q:\n%s", forbidden, html)
		}
	}
	// The only ids are the generated heading ids, on h1–h3.
	ids := regexp.MustCompile(`<([a-z0-9]+)[^>]* id="([^"]*)"`).FindAllStringSubmatch(low, -1)
	for _, m := range ids {
		if !regexp.MustCompile(`^h[1-3]$`).MatchString(m[1]) || !regexp.MustCompile(`^h-[0-9]+$`).MatchString(m[2]) {
			t.Errorf("unexpected id %q on <%s>", m[2], m[1])
		}
	}
}

// Structure survives sanitising — a policy that drops everything would pass
// the test above and be useless.
func TestRenderDocKeepsStructure(t *testing.T) {
	html := renderDoc("kitchen-sink.md", fixture(t, "kitchen-sink.md")).HTML
	for _, want := range []string{"<h1", "<h2", "<ul", "<ol", "<li", "<table", "<th", "<td",
		"<pre", "<code", "<blockquote", "<strong", "<em", "<del", "<hr", "class="} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered HTML is missing %q:\n%s", want, html)
		}
	}
	// The anchor survives as an ELEMENT while the href does not: the reader
	// still sees that something was linked (and what its text was), the drawer
	// offers the target separately, and an href-less anchor navigates nothing.
	if !strings.Contains(html, "<a") {
		t.Error("the anchor element was stripped, so link text is indistinguishable from prose")
	}
	if !strings.Contains(html, "link") {
		t.Error("link text was dropped along with the href")
	}
}

// Links are extracted before sanitising and returned verbatim; the frontend
// classifies them (spec R2.4).
func TestRenderDocExtractsLinks(t *testing.T) {
	got := renderDoc("kitchen-sink.md", fixture(t, "kitchen-sink.md"))
	var hrefs []string
	for _, l := range got.Links {
		hrefs = append(hrefs, l.Href)
	}
	joined := strings.Join(hrefs, ",")
	for _, want := range []string{"./other.md", "https://example.com/path", "javascript:alert(1)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("links %v are missing %q", hrefs, want)
		}
	}
	for _, l := range got.Links {
		if l.Href == "./other.md" && l.Text != "link" {
			t.Errorf("link text = %q, want %q", l.Text, "link")
		}
	}
}

// Highlighting for anything that is not markdown, chosen by filename.
func TestRenderDocHighlightsSource(t *testing.T) {
	got := renderDoc("main.go", "package main\n\nfunc main() { println(\"hi\") }\n")
	if got.Kind != "text" {
		t.Errorf("kind = %q, want text", got.Kind)
	}
	if got.Lang == "" {
		t.Error("no lexer was chosen for a .go file")
	}
	if !strings.Contains(got.HTML, "class=") {
		t.Error("highlighted output carries no classes, so the stylesheet cannot reach it")
	}
	if strings.Contains(got.HTML, " style=") {
		t.Error("inline styles survived: the sanitizer policy forbids them, so highlighting must use classes")
	}
	if got.CSS == "" {
		t.Error("no stylesheet was returned for highlighted output")
	}
}

// An unknown extension still renders as plain text rather than erroring.
func TestRenderDocFallsBackToPlainText(t *testing.T) {
	got := renderDoc("notes.unknownext", "just some text\n<script>x</script>\n")
	if got.Kind != "text" {
		t.Errorf("kind = %q, want text", got.Kind)
	}
	if strings.Contains(strings.ToLower(got.HTML), "<script") {
		t.Error("a script tag survived the text path")
	}
	if !strings.Contains(got.HTML, "just some text") {
		t.Error("the text itself was lost")
	}
}

// The real corpus: this repository's own resume doc exercises tables, nested
// lists, long fences and inline HTML at realistic size. Skipped in the
// exported tree, where the export deletes it.
func TestRenderDocHandlesThisRepositorysOwnDocs(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("docs", "PROJECT_STATE.md"))
	if err != nil {
		t.Skip("PROJECT_STATE.md is absent: this is an exported tree")
	}
	got := renderDoc("docs/PROJECT_STATE.md", string(src))
	if len(got.HTML) < 10_000 {
		t.Errorf("rendered only %d bytes of HTML from a %d byte document", len(got.HTML), len(src))
	}
	if !strings.Contains(got.HTML, "<h2") {
		t.Error("no headings survived")
	}
	if strings.Contains(strings.ToLower(got.HTML), "href=") {
		t.Error("an href survived on the real corpus")
	}
}

func TestRenderDocHeadings(t *testing.T) {
	got := renderDoc("a.md", "# A\n\n## B\n\n### C\n\n#### D\n")
	want := []DocHeading{{1, "A", "h-1"}, {2, "B", "h-2"}, {3, "C", "h-3"}}
	if len(got.Headings) != len(want) {
		t.Fatalf("headings = %+v, want %+v", got.Headings, want)
	}
	for i := range want {
		if got.Headings[i] != want[i] {
			t.Errorf("heading %d = %+v, want %+v", i, got.Headings[i], want[i])
		}
	}
	for _, tag := range []string{`<h1 id="h-1">`, `<h2 id="h-2">`, `<h3 id="h-3">`} {
		if !strings.Contains(got.HTML, tag) {
			t.Errorf("missing %s in %s", tag, got.HTML)
		}
	}
	if strings.Contains(got.HTML, `<h4 id=`) {
		t.Error("h4 must not get an id")
	}
	if text := renderDoc("a.txt", "# A"); text.Headings != nil {
		t.Error("text files have no headings")
	}
}

func TestHeadingTextIsPlain(t *testing.T) {
	got := renderDoc("a.md", "## **Bold** `code`\n")
	if len(got.Headings) != 1 || got.Headings[0].Text != "Bold code" {
		t.Fatalf("headings = %+v, want one with text %q", got.Headings, "Bold code")
	}
}

// The sanitizer is checked directly: goldmark already drops raw HTML, so a
// markdown-level test would pass without the policy doing anything.
func TestSanitizerIDPolicy(t *testing.T) {
	p := docSanitizer()
	if out := p.Sanitize(`<h2 id="h-1">x</h2>`); !strings.Contains(out, `id="h-1"`) {
		t.Errorf("generated heading id dropped: %s", out)
	}
	for _, in := range []string{`<p id="h-1">x</p>`, `<h2 id="h-1x">x</h2>`, `<h2 id="x">x</h2>`, `<h4 id="h-1">x</h4>`} {
		if out := p.Sanitize(in); strings.Contains(out, "id=") {
			t.Errorf("%s kept an id: %s", in, out)
		}
	}
	if out := p.Sanitize(`<a href="#h-1">x</a>`); strings.Contains(out, "href") {
		t.Errorf("href survived: %s", out)
	}
}

// The contents nav is built by Go after sanitizing: its hrefs are exactly the
// generated heading targets, its text is escaped, and the sanitized body
// still carries no href at all.
func TestContentsHTML(t *testing.T) {
	got := renderDoc("a.md", "# One\n\n## Two \\<b\\> &\n\n### Three\n\n[link](https://example.com)\n")
	hrefs := regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(got.ContentsHTML, -1)
	var list []string
	for _, h := range hrefs {
		list = append(list, h[1])
	}
	if strings.Join(list, ",") != "#h-1,#h-2,#h-3" {
		t.Errorf("contents hrefs = %v", list)
	}
	if !strings.HasPrefix(got.ContentsHTML, `<nav class="doc-contents"`) {
		t.Errorf("contents = %s", got.ContentsHTML)
	}
	if strings.Contains(got.ContentsHTML, "<b>") || !strings.Contains(got.ContentsHTML, "&lt;b&gt;") {
		t.Errorf("heading text not escaped: %s", got.ContentsHTML)
	}
	if strings.Contains(got.HTML, "href") {
		t.Error("the document body gained an href")
	}
	if few := renderDoc("a.md", "# One\n\n## Two\n"); few.ContentsHTML != "" {
		t.Error("fewer than 3 headings must give no contents")
	}
}

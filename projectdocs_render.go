package main

// Doc viewer, rendering half. This runs in Go rather than in the webview
// deliberately (spec R2.2): the webview is where this app's Go bindings live
// on `window`, the frontend therefore parses nothing, and these assertions run
// in the suite CI actually executes — CI runs Go and the node tests, never
// Playwright.
//
// Two layers live here. goldmark does not emit raw HTML or dangerous URLs
// unless given html.WithUnsafe(), which it is not. bluemonday then sanitizes
// the result anyway, because a renderer's safety flag is a promise and a
// sanitizer is a check.

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"
)

// docChromaStyle is the highlighting theme. Dark, to match the frame CSS.
const docChromaStyle = "github-dark"

var docMarkdownExt = map[string]bool{".md": true, ".markdown": true}

// DocLink is one link found in a document, href exactly as written. Go makes
// no judgement about it; the frontend classifies (spec R2.4).
type DocLink struct {
	Text string `json:"text"`
	Href string `json:"href"`
}

// DocRender is everything the viewer needs for one document.
type DocRender struct {
	HTML  string    `json:"html"` // sanitized, ready for srcdoc
	CSS   string    `json:"css"`  // highlighting stylesheet, "" when unused
	Kind  string    `json:"kind"` // "markdown" | "text"
	Lang  string    `json:"lang"` // chroma lexer name, "" for markdown
	Links []DocLink `json:"links"`
	// Headings are h1–h3 in document order, markdown only. Each carries the
	// id Go put on its tag (h-1, h-2, …): the ONLY ids the sanitizer lets
	// through, so the contents panel can target them and author content can't.
	Headings []DocHeading `json:"headings"`
	// ContentsHTML is a trusted <nav> of "#h-n" links, built here AFTER
	// sanitizing so author content never gains an href. "" below 3 headings.
	// The frontend shows it inside the frame under <base href="about:srcdoc">,
	// which keeps the jump in the document (Phase D Task 1, D-E11).
	ContentsHTML string `json:"contentsHtml"`
}

// DocHeading is one entry of a document's contents.
type DocHeading struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
	ID    string `json:"id"`
}

var (
	mdOnce sync.Once
	md     goldmark.Markdown

	policyOnce sync.Once
	policy     *bluemonday.Policy

	cssOnce sync.Once
	cssText string
)

func docMarkdown() goldmark.Markdown {
	mdOnce.Do(func() {
		md = goldmark.New(
			// GFM covers what the corpus uses: tables, task lists,
			// strikethrough, autolinks.
			goldmark.WithExtensions(
				extension.GFM,
				highlighting.NewHighlighting(
					highlighting.WithStyle(docChromaStyle),
					// Classes, not inline styles: the sanitizer forbids a
					// style attribute, so inline highlighting would be
					// stripped and every fence would render unstyled.
					highlighting.WithFormatOptions(chromahtml.WithClasses(true)),
				),
			),
			// NOTE: no html.WithUnsafe(). Raw HTML in a document is not
			// rendered, which is the first of the two layers here.
		)
	})
	return md
}

// docSanitizer is an allowlist: structure and highlighting classes, nothing
// else. No href (spec R2.2 — with no href there is nothing in the frame to
// navigate to, so link inertness stops depending on engine behaviour), no src,
// no style, no id, no event attributes.
//
// AllowAttrs(...).OnElements("input") already registers "input" in the
// policy's element table (confirmed by reading bluemonday's policy.go: an
// OnElements call creates the elsAndAttrs entry itself), so a trailing
// AllowElements("input") is redundant. It is kept anyway — it costs nothing,
// documents intent for the next reader, and does not depend on that detail
// staying true across a bluemonday upgrade.
func docSanitizer() *bluemonday.Policy {
	policyOnce.Do(func() {
		p := bluemonday.NewPolicy()
		p.AllowElements(
			"p", "h1", "h2", "h3", "h4", "h5", "h6",
			"ul", "ol", "li", "dl", "dt", "dd",
			"pre", "code", "blockquote", "hr", "br",
			"em", "strong", "del", "sup", "sub", "span", "div",
			"table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption",
			// "a" is allowed as an ELEMENT while href is never allowed as an
			// attribute. An anchor with no href navigates nothing and is not
			// even focusable, so it is as inert as bare text — but it keeps
			// link text visually distinguishable, which in a plan or spec
			// document is most of the prose. Stripping the element outright
			// (the first version of this policy) made "see [the spec](...)"
			// render identically to ordinary text, hiding from the reader that
			// there was a target at all. The targets are listed in the drawer.
			"a",
		)
		// Task lists render as a disabled checkbox. Allowed narrowly, because
		// a checklist is most of what a plan document IS.
		p.AllowAttrs("type").Matching(bluemonday.Paragraph).OnElements("input")
		p.AllowAttrs("checked", "disabled").OnElements("input")
		p.AllowElements("input")
		// Highlighting is class-driven, so classes are the one attribute that
		// must survive.
		p.AllowAttrs("class").Matching(bluemonday.SpaceSeparatedTokens).
			OnElements("span", "code", "pre", "div", "table", "tr", "td", "th", "li", "p")
		// An anchor is the ONE element AllowElements is not enough for: with no
		// attribute surviving the policy, bluemonday drops the element too, so
		// link text collapsed into prose. Verified against v1.0.27 with a
		// standalone probe: AllowElements("p","a") keeps <p> and discards <a>,
		// while AllowNoAttrs().OnElements("a") keeps <a>. Nothing here ever
		// allows href, so the anchor stays inert.
		p.AllowNoAttrs().OnElements("a")
		p.AllowAttrs("align").Matching(bluemonday.Paragraph).OnElements("th", "td")
		// Heading ids, exactly the shape markHeadings generates. Goldmark's
		// attribute syntax is not enabled and raw HTML is not rendered, so
		// author content can't produce an id; the exact pattern means a
		// sanitizer-level bypass couldn't either.
		p.AllowAttrs("id").Matching(docHeadingID).OnElements("h1", "h2", "h3")
		policy = p
	})
	return policy
}

// docChromaCSS is the stylesheet for the highlighting classes, generated once
// from a static style name. It is trusted output, and it goes into the frame's
// own <style>, not through the sanitizer.
func docChromaCSS() string {
	cssOnce.Do(func() {
		style := styles.Get(docChromaStyle)
		if style == nil {
			style = styles.Fallback
		}
		var b bytes.Buffer
		f := chromahtml.New(chromahtml.WithClasses(true))
		if err := f.WriteCSS(&b, style); err != nil {
			cssText = ""
			return
		}
		cssText = b.String()
	})
	return cssText
}

// renderDoc renders one document. It never returns an error: an unparseable
// document is not a thing markdown has, and a lexer miss falls back to plain
// text rather than failing the read the user asked for.
//
// Markdown is parsed and rendered as two separate steps — mirroring what
// goldmark's own Convert does internally (parse, then render the same AST) —
// rather than through Convert directly. That split is load-bearing, not
// stylistic: goldmark's HTML renderer refuses to emit a "dangerous" URL
// (javascript:, vbscript:, file:, most data:) as an href WHENEVER
// html.WithUnsafe is not set (verified by reading
// renderer/html/html.go — IsDangerousURL and its three call sites are gated
// on `r.Unsafe`, not on anything raw-HTML-specific). That is a second,
// independent reason a javascript: link's href never reaches the sanitized
// HTML — on top of bluemonday dropping every href regardless of scheme — but
// it also means the ORIGINAL plan (extracting links by re-tokenizing the
// rendered HTML) can never recover that href: by the time HTML exists, this
// document's own javascript: link has already been rewritten to `href=""`
// and extraction would silently lose it. Reading it from the AST's Link/
// AutoLink nodes instead — before the renderer ever touches it — gets the
// destination exactly as parsed, independent of the renderer's own safety
// net, which is what the frontend's classifier (spec R2.4) needs to see.
func renderDoc(rel, src string) DocRender {
	if docMarkdownExt[strings.ToLower(filepath.Ext(rel))] {
		source := []byte(src)
		doc := docMarkdown().Parser().Parse(text.NewReader(source))
		headings := markHeadings(doc, source)
		var raw bytes.Buffer
		if err := docMarkdown().Renderer().Render(&raw, source, doc); err != nil {
			// goldmark only errors on a writer failure, which a bytes.Buffer
			// cannot have — but returning the source as text beats a panic.
			return renderAsText(rel, src)
		}
		return DocRender{
			HTML:         docSanitizer().Sanitize(raw.String()),
			CSS:          docChromaCSS(),
			Kind:         "markdown",
			Links:        extractLinks(doc, source),
			Headings:     headings,
			ContentsHTML: contentsHTML(headings),
		}
	}
	return renderAsText(rel, src)
}

func renderAsText(rel, src string) DocRender {
	lexer := lexers.Match(filepath.Base(rel))
	if lexer == nil {
		lexer = lexers.Analyse(src)
	}
	lang := ""
	var out bytes.Buffer
	if lexer != nil {
		lang = lexer.Config().Name
		style := styles.Get(docChromaStyle)
		if style == nil {
			style = styles.Fallback
		}
		it, err := lexer.Tokenise(nil, src)
		if err == nil {
			f := chromahtml.New(chromahtml.WithClasses(true), chromahtml.WithLineNumbers(true))
			if err := f.Format(&out, style, it); err != nil {
				out.Reset()
			}
		}
	}
	if out.Len() == 0 {
		// No lexer, or highlighting failed: emit the text escaped inside a
		// pre, which the sanitizer will pass through untouched.
		out.WriteString("<pre><code>")
		out.WriteString(html.EscapeString(src))
		out.WriteString("</code></pre>")
	}
	return DocRender{
		HTML: docSanitizer().Sanitize(out.String()),
		CSS:  docChromaCSS(),
		Kind: "text",
		Lang: lang,
	}
}

// extractLinks reads links out of the PARSED AST, before the HTML renderer
// ever runs — not out of the rendered HTML, and that is deliberate (see the
// long comment on renderDoc). Hrefs are returned verbatim, including a
// javascript: one — the frontend's classifier is what decides such a link is
// inert, and hiding it here would hide it from the classifier's tests too.
var docHeadingID = regexp.MustCompile(`^h-[0-9]{1,5}$`)

// markHeadings gives h1–h3 the ids h-1, h-2, … in document order, before the
// renderer runs, and returns them with their plain text.
func markHeadings(doc gast.Node, source []byte) []DocHeading {
	var out []DocHeading
	_ = gast.Walk(doc, func(n gast.Node, entering bool) (gast.WalkStatus, error) {
		h, ok := n.(*gast.Heading)
		if !entering || !ok {
			return gast.WalkContinue, nil
		}
		if h.Level <= 3 {
			id := fmt.Sprintf("h-%d", len(out)+1)
			h.SetAttributeString("id", []byte(id))
			out = append(out, DocHeading{Level: h.Level, Text: plainText(h, source), ID: id})
		}
		return gast.WalkSkipChildren, nil
	})
	return out
}

// contentsHTML builds the contents nav from Go's own heading list. The only
// href values are the generated "#h-n" targets; text is escaped.
func contentsHTML(hs []DocHeading) string {
	if len(hs) < 3 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<nav class="doc-contents" aria-label="Contents"><ol>`)
	for _, h := range hs {
		fmt.Fprintf(&b, `<li class="l%d"><a href="#%s">%s</a></li>`, h.Level, h.ID, html.EscapeString(h.Text))
	}
	b.WriteString(`</ol></nav>`)
	return b.String()
}

// plainText joins a node's text and code-span segments, dropping markup.
func plainText(n gast.Node, source []byte) string {
	var b strings.Builder
	_ = gast.Walk(n, func(c gast.Node, entering bool) (gast.WalkStatus, error) {
		if !entering {
			return gast.WalkContinue, nil
		}
		if t, ok := c.(*gast.Text); ok {
			// Raw segment bytes keep markdown escapes ("\<"); unescape them
			// the way the HTML renderer does.
			b.Write(util.UnescapePunctuations(t.Segment.Value(source)))
			if t.SoftLineBreak() || t.HardLineBreak() {
				b.WriteByte(' ')
			}
		}
		if s, ok := c.(*gast.String); ok {
			b.Write(s.Value)
		}
		return gast.WalkContinue, nil
	})
	return strings.Join(strings.Fields(b.String()), " ")
}

func extractLinks(doc gast.Node, source []byte) []DocLink {
	var links []DocLink
	_ = gast.Walk(doc, func(n gast.Node, entering bool) (gast.WalkStatus, error) {
		if !entering {
			return gast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *gast.Link:
			links = append(links, DocLink{
				Text: strings.TrimSpace(string(v.Text(source))),
				Href: string(v.Destination),
			})
		case *gast.AutoLink:
			links = append(links, DocLink{
				Text: strings.TrimSpace(string(v.Text(source))),
				Href: string(v.URL(source)),
			})
		}
		return gast.WalkContinue, nil
	})
	return links
}

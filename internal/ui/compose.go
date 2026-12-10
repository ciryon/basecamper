package ui

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	ghtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"

	"github.com/ciryon/basecamper/internal/bc"
)

// markdown builds a converter for composer text. HTML typed by hand is not
// understood as HTML: it is shown as the text it is.
func markdown(linkify bool) goldmark.Markdown {
	var blocks, inlines []util.PrioritizedValue
	for _, p := range parser.DefaultBlockParsers() {
		if isHTMLBlock(p.Value) {
			continue
		}
		blocks = append(blocks, p)
	}
	for _, p := range parser.DefaultInlineParsers() {
		if isRawHTML(p.Value) {
			continue
		}
		inlines = append(inlines, p)
	}
	exts := []goldmark.Extender{extension.Strikethrough}
	if linkify {
		exts = append(exts, extension.Linkify)
	}
	return goldmark.New(
		goldmark.WithParser(parser.NewParser(
			parser.WithBlockParsers(blocks...),
			parser.WithInlineParsers(inlines...),
			parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		)),
		goldmark.WithExtensions(exts...),
		goldmark.WithRendererOptions(ghtml.WithHardWraps()),
	)
}

func isHTMLBlock(v any) bool { return fmt.Sprintf("%T", v) == "*parser.htmlBlockParser" }
func isRawHTML(v any) bool   { return fmt.Sprintf("%T", v) == "*parser.rawHTMLParser" }

var (
	mdDetect = markdown(false)
	mdFull   = markdown(true)

	plainTagRE = regexp.MustCompile(`</?p>|<br ?/?>`)
	headingRE  = regexp.MustCompile(`<(/?)h[2-6]>`)
	preOpenRE  = regexp.MustCompile(`<pre><code[^>]*>`)
	betweenRE  = regexp.MustCompile(`>\n+<`)
)

func convert(md goldmark.Markdown, text string) string {
	var buf bytes.Buffer
	if err := md.Convert([]byte(text), &buf); err != nil {
		return ""
	}
	return strings.TrimSpace(buf.String())
}

// formatted reports whether text uses Markdown that changes how it looks:
// emphasis, a heading, a list, a quote, code or a named link.
func formatted(text string) bool {
	out := convert(mdDetect, text)
	return strings.Contains(plainTagRE.ReplaceAllString(out, ""), "<")
}

// richHTML turns Markdown into the HTML Basecamp keeps for a rich line.
func richHTML(text string) string {
	out := convert(mdFull, text)
	out = headingRE.ReplaceAllString(out, "<${1}h1>") // Basecamp has one heading level
	out = preOpenRE.ReplaceAllString(out, "<pre>")
	out = strings.ReplaceAll(out, "</code></pre>", "</pre>")
	out = betweenRE.ReplaceAllString(out, "><")
	out = strings.ReplaceAll(out, "</p><p>", "<br><br>")
	out = strings.ReplaceAll(out, "<p>", "<div>")
	out = strings.ReplaceAll(out, "</p>", "</div>")
	out = strings.ReplaceAll(out, "<br />", "<br>")
	return strings.ReplaceAll(out, "<br>\n", "<br>")
}

// mdEscape escapes a name the way the Markdown converter escapes text.
func mdEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// compose turns what was typed into what to send, and says whether it is
// HTML. Text without Markdown or mentions goes out as the plain text it is;
// always sends HTML, which an edit needs.
func compose(text string, people []bc.Person, always bool) (string, bool) {
	if formatted(text) || always {
		out, _ := mentionTags(richHTML(text), people, mdEscape)
		return out, true
	}
	return withMentions(text, people)
}

// editHTML is the HTML to store for an edited line.
func editHTML(text string, people []bc.Person) string {
	out, _ := compose(text, people, true)
	if out == "" {
		out = html.EscapeString(text)
	}
	return out
}

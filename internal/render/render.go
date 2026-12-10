// Package render turns Basecamp chat line content into styled terminal text.
package render

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Styles are the looks the renderer uses; the UI theme fills them in.
type Styles struct {
	Text    lipgloss.Style
	Link    lipgloss.Style
	Mention lipgloss.Style
	Code    lipgloss.Style
	Quote   lipgloss.Style // the bar and text of a blockquote
	Chip    lipgloss.Style // files and images
	Border  lipgloss.Style // table borders
	Header  lipgloss.Style // table header cells
}

var figureRE = regexp.MustCompile(`(?i)<(/?)(?:figure|figcaption)\b`)

var urlRE = regexp.MustCompile(`https?://[^\s<>"]+[^\s<>".,;:!?)\]]`)

// Plain renders a plain-text line: wrapped, with URLs styled as links.
func Plain(text string, width int, st Styles) string {
	var b strings.Builder
	last := 0
	for _, loc := range urlRE.FindAllStringIndex(text, -1) {
		b.WriteString(st.Text.Render(text[last:loc[0]]))
		u := text[loc[0]:loc[1]]
		b.WriteString(st.Link.Hyperlink(u).Render(u))
		last = loc[1]
	}
	b.WriteString(st.Text.Render(text[last:]))
	return wrap(b.String(), width)
}

// HTML renders rich line content to at most width columns.
func HTML(content string, width int, st Styles) string {
	if width < 10 {
		width = 10
	}
	// <figure> may not sit inside <p> in HTML, so the parser would lift a
	// mention's figure out of its bc-attachment. Spans survive in place.
	content = figureRE.ReplaceAllString(content, "<${1}span")
	nodes, err := html.ParseFragment(strings.NewReader(content), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return Plain(content, width, st)
	}
	r := &renderer{st: st, width: width}
	for _, n := range nodes {
		r.node(n, inline{})
	}
	r.flush()
	return strings.TrimRight(strings.Join(r.blocks, "\n"), "\n ")
}

func wrap(s string, width int) string {
	if width < 1 {
		return s
	}
	return lipgloss.Wrap(s, width, "")
}

// inline is the text formatting in effect while walking the tree.
type inline struct {
	bold, italic, strike, code, pre bool
	href                            string
}

type renderer struct {
	st      Styles
	width   int
	blocks  []string
	cur     strings.Builder // the paragraph being built (styled)
	curLen  int             // visible characters written to cur
	prefix  []string        // list / quote prefixes for the current block
	space   bool            // last thing written was whitespace
	brEnded bool            // the last thing was a line break ending a line of text
}

func (r *renderer) style(in inline) lipgloss.Style {
	s := r.st.Text
	switch {
	case in.code:
		s = r.st.Code
	case in.href != "":
		s = r.st.Link.Hyperlink(in.href)
	}
	if in.bold {
		s = s.Bold(true)
	}
	if in.italic {
		s = s.Italic(true)
	}
	if in.strike {
		s = s.Strikethrough(true)
	}
	return s
}

func (r *renderer) write(text string, s lipgloss.Style) {
	if text == "" {
		return
	}
	r.brEnded = false
	r.cur.WriteString(s.Render(text))
	r.curLen += len(text)
	r.space = strings.HasSuffix(text, " ") || strings.HasSuffix(text, "\n")
}

// preText writes preformatted text, keeping its line breaks.
func (r *renderer) preText(t string, in inline) {
	for i, ln := range strings.Split(t, "\n") {
		if i > 0 {
			r.cur.WriteString("\n")
			r.space = true
		}
		r.write(ln, r.style(in))
	}
}

// collapse folds runs of whitespace the way a browser would.
func collapse(t string) (out string, lead, trail bool) {
	if t == "" {
		return "", false, false
	}
	isSpace := func(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\r' }
	lead, trail = isSpace(t[0]), isSpace(t[len(t)-1])
	return strings.Join(strings.Fields(t), " "), lead, trail
}

func (r *renderer) inlineText(t string, in inline) {
	if in.pre {
		r.preText(t, in)
		return
	}
	body, lead, trail := collapse(t)
	if body == "" {
		if (lead || trail) && r.curLen > 0 && !r.space {
			r.write(" ", r.style(in))
		}
		return
	}
	if lead && r.curLen > 0 && !r.space {
		body = " " + body
	}
	if trail {
		body += " "
	}
	r.write(body, r.style(in))
}

// flush ends the current paragraph and adds it to the output.
func (r *renderer) flush() {
	s := strings.TrimRight(r.cur.String(), " ")
	r.cur.Reset()
	r.curLen, r.space = 0, false
	if strings.TrimSpace(stripANSI(s)) == "" {
		return
	}
	r.blocks = append(r.blocks, r.indent(s))
}

// indent wraps s and puts the active list/quote prefixes in front; the first
// prefix line shows the marker, following lines are aligned under it.
func (r *renderer) indent(s string) string {
	first, rest := "", ""
	for _, p := range r.prefix {
		first += p
		if strings.Contains(p, "▎") {
			rest += p
		} else {
			rest += strings.Repeat(" ", lipgloss.Width(p))
		}
	}
	lines := strings.Split(wrap(s, r.width-lipgloss.Width(first)), "\n")
	for i := range lines {
		if i == 0 {
			lines[i] = first + lines[i]
		} else {
			lines[i] = rest + lines[i]
		}
	}
	// A marker is shown once: later paragraphs of the same item align under it.
	for i, p := range r.prefix {
		if !strings.Contains(p, "▎") {
			r.prefix[i] = strings.Repeat(" ", lipgloss.Width(p))
		}
	}
	return strings.Join(lines, "\n")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(textOf(c))
	}
	return b.String()
}

func (r *renderer) children(n *html.Node, in inline) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		r.node(c, in)
	}
}

func (r *renderer) block(n *html.Node, in inline) {
	r.flush()
	r.children(n, in)
	r.flush()
}

func (r *renderer) node(n *html.Node, in inline) {
	switch n.Type {
	case html.TextNode:
		r.inlineText(n.Data, in)
		return
	case html.ElementNode:
	default:
		r.children(n, in)
		return
	}

	switch n.Data {
	case "br":
		if r.curLen == 0 {
			// A second break in a row is an empty line; more are not shown.
			if n := len(r.blocks); r.brEnded && n > 0 && r.blocks[n-1] != "" {
				r.blocks = append(r.blocks, "")
			}
			return
		}
		r.flush()
		r.brEnded = true
		return
	case "strong", "b":
		in.bold = true
		r.children(n, in)
	case "em", "i":
		in.italic = true
		r.children(n, in)
	case "del", "s", "strike":
		in.strike = true
		r.children(n, in)
	case "code":
		in.code = true
		r.children(n, in)
	case "a":
		in.href = attr(n, "href")
		r.children(n, in)
	case "h1", "h2", "h3", "h4":
		in.bold = true
		r.block(n, in)
	case "pre":
		in.pre, in.code = true, true
		r.block(n, in)
	case "blockquote":
		r.flush()
		r.prefix = append(r.prefix, r.st.Quote.Render("▎ "))
		in.italic = true
		r.children(n, in)
		r.flush()
		r.prefix = r.prefix[:len(r.prefix)-1]
	case "ul", "ol":
		r.flush()
		i := 0
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || c.Data != "li" {
				continue
			}
			i++
			marker := "• "
			if n.Data == "ol" {
				marker = fmt.Sprintf("%d. ", i)
			}
			r.prefix = append(r.prefix, r.st.Quote.Render(marker))
			r.children(c, in)
			r.flush()
			r.prefix = r.prefix[:len(r.prefix)-1]
		}
	case "table":
		r.flush()
		r.table(n)
	case "bc-attachment":
		r.attachment(n, in)
	case "img":
		alt := attr(n, "alt")
		if alt == "" {
			alt = "image"
		}
		r.write("▣ "+alt, r.st.Chip)
	case "figure":
		// Wrapper around tables and attachments; a figcaption alone is its text.
		r.children(n, in)
	case "p", "div", "li", "figcaption", "section", "tr":
		r.block(n, in)
	case "script", "style", "head":
	default:
		r.children(n, in)
	}
}

func (r *renderer) attachment(n *html.Node, in inline) {
	ct := attr(n, "content-type")
	if strings.Contains(ct, "mention") {
		name := strings.TrimSpace(strings.Join(strings.Fields(textOf(n)), " "))
		if name == "" {
			name = "someone"
		}
		if r.curLen > 0 && !r.space {
			r.write(" ", r.style(in))
		}
		r.write("@"+name, r.st.Mention)
		return
	}
	name := attr(n, "filename")
	if name == "" {
		name = attr(n, "caption")
	}
	if name == "" {
		name = strings.TrimSpace(strings.Join(strings.Fields(textOf(n)), " "))
	}
	if name == "" {
		name = "attachment"
	}
	icon := "▤ "
	if strings.HasPrefix(ct, "image/") {
		icon = "▣ "
	}
	s := r.st.Chip
	if u := attr(n, "href"); u != "" {
		s = s.Hyperlink(u)
	} else if u := attr(n, "url"); u != "" {
		s = s.Hyperlink(u)
	}
	if r.curLen > 0 && !r.space {
		r.write(" ", r.style(in))
	}
	r.write(icon+name, s)
}

func (r *renderer) table(n *html.Node) {
	var headers []string
	var rows [][]string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			var cells []string
			head := false
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type != html.ElementNode || (c.Data != "td" && c.Data != "th") {
					continue
				}
				head = head || c.Data == "th"
				cells = append(cells, strings.Join(strings.Fields(textOf(c)), " "))
			}
			if head && headers == nil && len(rows) == 0 {
				headers = cells
			} else if len(cells) > 0 {
				rows = append(rows, cells)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	if headers == nil && len(rows) == 0 {
		return
	}
	build := func() *table.Table {
		t := table.New().
			Border(lipgloss.RoundedBorder()).
			BorderStyle(r.st.Border).
			Wrap(true).
			StyleFunc(func(row, col int) lipgloss.Style {
				if row == table.HeaderRow {
					return r.st.Header.Padding(0, 1)
				}
				return r.st.Text.Padding(0, 1)
			}).
			Rows(rows...)
		if headers != nil {
			t = t.Headers(headers...)
		}
		return t
	}
	out := build().Render()
	if lipgloss.Width(out) > r.width {
		out = build().Width(r.width).Render()
	}
	r.blocks = append(r.blocks, out)
}

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;:]*[A-Za-z]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)")

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

// Strip removes styling; used by tests and for previews.
func Strip(s string) string { return stripANSI(s) }

// Source turns rich line content back into text to edit, as Markdown:
// line breaks, emphasis, headings, lists, quotes, code, links, and "@Name"
// for mentions.
func Source(content string) string {
	content = figureRE.ReplaceAllString(content, "<${1}span")
	nodes, err := html.ParseFragment(strings.NewReader(content), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return content
	}
	var b strings.Builder
	brk := func() {
		if s := b.String(); s != "" && !strings.HasSuffix(s, "\n") {
			b.WriteString("\n")
		}
	}
	// para leaves an empty line before what comes next.
	para := func() {
		brk()
		if s := b.String(); s != "" && !strings.HasSuffix(s, "\n\n") {
			b.WriteString("\n")
		}
	}
	// wrapIn puts a Markdown mark around what kids writes, when it writes.
	wrapIn := func(mark string, kids func()) {
		at := b.Len()
		kids()
		inner := b.String()[at:]
		if strings.TrimSpace(inner) == "" {
			return
		}
		head := b.String()[:at]
		lead := inner[:len(inner)-len(strings.TrimLeft(inner, " "))]
		trail := inner[len(strings.TrimRight(inner, " ")):]
		b.Reset()
		b.WriteString(head + lead + mark + strings.TrimSpace(inner) + mark + trail)
	}
	var walk func(n *html.Node, pre bool)
	walk = func(n *html.Node, pre bool) {
		if n.Type == html.TextNode {
			t := n.Data
			if !pre {
				t = strings.Join(strings.Fields(t), " ")
				if t == "" {
					if n.Data != "" && b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") && !strings.HasSuffix(b.String(), " ") {
						b.WriteString(" ")
					}
					return
				}
				if n.Data[0] == ' ' || n.Data[0] == '\n' {
					if s := b.String(); s != "" && !strings.HasSuffix(s, "\n") && !strings.HasSuffix(s, " ") {
						t = " " + t
					}
				}
				if last := n.Data[len(n.Data)-1]; last == ' ' || last == '\n' {
					t += " "
				}
			}
			b.WriteString(t)
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		kids := func() {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, pre)
			}
		}
		switch n.Data {
		case "br":
			b.WriteString("\n")
		case "a":
			href, text := attr(n, "href"), strings.TrimSpace(textOf(n))
			switch {
			case href == "" || text == href:
				b.WriteString(text)
			case text == "" || strings.HasSuffix(text, "…") || strings.Contains(href, text):
				b.WriteString(href) // an address shortened for display
			default:
				b.WriteString("[" + text + "](" + href + ")")
			}
		case "bc-attachment":
			name := strings.Join(strings.Fields(textOf(n)), " ")
			if strings.Contains(attr(n, "content-type"), "mention") && name != "" {
				b.WriteString("@" + name)
			} else if name != "" {
				b.WriteString(name)
			}
		case "pre":
			para()
			b.WriteString("```\n")
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, true)
			}
			brk()
			b.WriteString("```\n")
			para()
		case "strong", "b":
			wrapIn("**", kids)
		case "em", "i":
			wrapIn("*", kids)
		case "del", "s", "strike":
			wrapIn("~~", kids)
		case "code":
			if pre {
				kids()
			} else {
				wrapIn("`", kids)
			}
		case "li":
			brk()
			marker := "- "
			if n.Parent != nil && n.Parent.Data == "ol" {
				i := 1
				for s := n.PrevSibling; s != nil; s = s.PrevSibling {
					if s.Type == html.ElementNode && s.Data == "li" {
						i++
					}
				}
				marker = fmt.Sprintf("%d. ", i)
			}
			b.WriteString(marker)
			kids()
			brk()
		case "h1", "h2", "h3", "h4":
			para()
			b.WriteString("# ")
			kids()
			para()
		case "blockquote":
			para()
			at := b.Len()
			kids()
			quoted := strings.TrimSpace(b.String()[at:])
			head := b.String()[:at]
			b.Reset()
			b.WriteString(head)
			for _, ln := range strings.Split(quoted, "\n") {
				b.WriteString("> " + ln + "\n")
			}
			para()
		case "ul", "ol":
			if n.Parent != nil && n.Parent.Data == "li" {
				brk()
				kids()
				brk()
				break
			}
			para()
			kids()
			para()
		case "p", "div", "table", "tr", "section":
			brk()
			kids()
			brk()
		case "td", "th":
			kids()
			b.WriteString("  ")
		case "script", "style", "head":
		default:
			kids()
		}
	}
	for _, n := range nodes {
		walk(n, false)
	}
	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

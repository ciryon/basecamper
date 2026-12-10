package render

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func plain(t *testing.T, html string, width int) string {
	t.Helper()
	return Strip(HTML(html, width, Styles{}))
}

func TestHTML(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"paragraph", `<p dir="auto">Anna, is the report ready?</p>`, "Anna, is the report ready?"},
		{"inline", `<div>one <strong>two</strong> <em>three</em><del>four</del></div>`, "one two threefour"},
		{"breaks", `<strong>Title</strong> (x)<br>second line<br><br>third`, "Title (x)\nsecond line\n\nthird"},
		{"two paragraphs", `<p>a</p><p>b</p>`, "a\nb"},
		{"link", `<p>see <a href="https://example.com/x">the page</a> now</p>`, "see the page now"},
		{"list", `<ul><li>one</li><li>two</li></ul>`, "• one\n• two"},
		{"ordered", `<ol><li>one</li><li>two</li></ol>`, "1. one\n2. two"},
		{"quote", `<blockquote>said</blockquote>after`, "▎ said\nafter"},
		{"mention", `<p>hey <bc-attachment sgid="x" content-type="application/vnd.basecamp.mention"><figure><img src="a.png"><figcaption>Anna</figcaption></figure></bc-attachment> look</p>`, "hey @Anna look"},
		{"file", `<bc-attachment content-type="application/pdf" filename="report.pdf" href="https://x/y"></bc-attachment>`, "▤ report.pdf"},
		{"entities", `<p>a &lt; b &amp; c</p>`, "a < b & c"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := plain(t, c.in, 80); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestWrapAndHangingIndent(t *testing.T) {
	got := plain(t, `<ul><li>alpha beta gamma delta</li></ul>`, 14)
	want := "• alpha beta\n  gamma delta"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTable(t *testing.T) {
	in := `before<figure><table><tbody><tr><th></th><th>Customer</th><th>Owner</th></tr><tr><td>🔴</td><td>Example Corp (A)</td><td>Anna</td></tr></tbody></table></figure>after`
	got := plain(t, in, 60)
	for _, s := range []string{"before", "Customer", "Example Corp (A)", "Anna", "after", "╭", "╯"} {
		if !strings.Contains(got, s) {
			t.Errorf("table output missing %q:\n%s", s, got)
		}
	}
	narrow := HTML(in, 24, Styles{})
	for _, ln := range strings.Split(narrow, "\n") {
		if w := lipgloss.Width(ln); w > 24 {
			t.Errorf("line wider than 24 (%d): %q", w, ln)
		}
	}
}

func TestPlain(t *testing.T) {
	got := Strip(Plain("look at https://example.com/a?b=1, ok", 80, Styles{}))
	if got != "look at https://example.com/a?b=1, ok" {
		t.Errorf("got %q", got)
	}
}

func TestSource(t *testing.T) {
	cases := []struct{ in, want string }{
		{"hello there", "hello there"},
		{"a &lt; b &amp; c", "a < b & c"},
		{"one<br>two", "one\ntwo"},
		{`<div>see <a href="https://example.com/x">https://example.com/x</a> now</div>`, "see https://example.com/x now"},
		{`<a href="https://example.com/a/very/long/path">example.com/a/very…</a>`, "https://example.com/a/very/long/path"},
		{`<a href="https://example.com">the site</a>`, "[the site](https://example.com)"},
		{`hi <bc-attachment sgid="x" content-type="application/vnd.basecamp.mention"><figure><img src="a.png"><figcaption>Ann Lee</figcaption></figure></bc-attachment> ok`, "hi @Ann Lee ok"},
		{"<div>first</div><div>second <strong>bold</strong></div>", "first\nsecond **bold**"},
		{"This is:<br>- one<br><br>## Header", "This is:\n- one\n\n## Header"},
		{"<h1>Top</h1><ul><li>a</li><li>b <em>c</em></li></ul><div>after</div>", "# Top\n\n- a\n- b *c*\n\nafter"},
		{"<ol><li>x</li><li>y</li></ol>", "1. x\n2. y"},
		{"<blockquote>said<br>twice</blockquote>ok", "> said\n> twice\n\nok"},
		{"<pre>a &lt; b\n  c</pre>", "```\na < b\n  c\n```"},
		{"use <code>go test</code> and <del>this</del>", "use `go test` and ~~this~~"},
	}
	for _, c := range cases {
		if got := Source(c.in); got != c.want {
			t.Errorf("Source(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

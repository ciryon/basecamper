package ui

import (
	"testing"

	"github.com/ciryon/basecamper/internal/bc"
)

func TestCompose(t *testing.T) {
	people := []bc.Person{{ID: 2, Name: "Pia", SGID: "sg-pia"}}
	cases := []struct {
		name, in, want string
		html           bool
	}{
		{"plain stays plain", "just words, 2 * 3 * 4 and snake_case_name", "just words, 2 * 3 * 4 and snake_case_name", false},
		{"a link alone is plain", "see https://example.com/x ok", "see https://example.com/x ok", false},
		{"typed html is text", "a <b> c & d", "a <b> c & d", false},
		{"two lines are plain", "one\ntwo", "one\ntwo", false},
		{"emphasis", "*Italic* and **bold** and ~~gone~~", "<div><em>Italic</em> and <strong>bold</strong> and <del>gone</del></div>", true},
		{"heading and list", "Intro:\n- one\n- two\n\n## Header", "<div>Intro:</div><ul><li>one</li><li>two</li></ul><h1>Header</h1>", true},
		{"paragraphs", "**a**\n\nb\nc", "<div><strong>a</strong><br><br>b<br>c</div>", true},
		{"code", "run `go test`\n\n```\nif a < b {\n}\n```", "<div>run <code>go test</code></div><pre>if a &lt; b {\n}\n</pre>", true},
		{"quote", "> said", "<blockquote><div>said</div></blockquote>", true},
		{"html is escaped when formatted", "**x** <script>", "<div><strong>x</strong> &lt;script&gt;</div>", true},
		{"links in formatted text", "**see** https://example.com/x", `<div><strong>see</strong> <a href="https://example.com/x">https://example.com/x</a></div>`, true},
		{"mention alone", "hi @Pia", `hi <bc-attachment sgid="sg-pia"></bc-attachment>`, true},
		{"mention in formatted text", "*hi* @Pia", `<div><em>hi</em> <bc-attachment sgid="sg-pia"></bc-attachment></div>`, true},
	}
	for _, c := range cases {
		got, isHTML := compose(c.in, people, false)
		if got != c.want || isHTML != c.html {
			t.Errorf("%s: compose(%q) = %q, %v; want %q, %v", c.name, c.in, got, isHTML, c.want, c.html)
		}
	}
	if got := editHTML("a < b\nplain", people); got != "<div>a &lt; b<br>plain</div>" {
		t.Errorf("editHTML plain = %q", got)
	}
}

package ui

import (
	"testing"

	"github.com/ciryon/basecamper/internal/bc"
)

func TestWithMentions(t *testing.T) {
	people := []bc.Person{{ID: 1, Name: "Pia", SGID: "S1"}, {ID: 2, Name: "Pia Larsson", SGID: "S2"}}
	cases := []struct {
		in, want string
		html     bool
	}{
		{"no mention here", "no mention here", false},
		{"mail me at a@b.se", "mail me at a@b.se", false},
		{"hey @Pia look", `hey <bc-attachment sgid="S1"></bc-attachment> look`, true},
		{"hey @pia larsson!", `hey <bc-attachment sgid="S2"></bc-attachment>!`, true},
		{"@Piano is not a person", "@Piano is not a person", false},
		{"a < b\n@Pia", `a &lt; b<br><bc-attachment sgid="S1"></bc-attachment>`, true},
	}
	for _, c := range cases {
		got, isHTML := withMentions(c.in, people)
		if got != c.want || isHTML != c.html {
			t.Errorf("withMentions(%q) = %q, %v; want %q, %v", c.in, got, isHTML, c.want, c.html)
		}
	}
}

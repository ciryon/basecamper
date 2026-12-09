package bc

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestClean(t *testing.T) {
	cases := map[string]string{
		"plain text":                                 "plain text",
		"CH stuff \u270c\ufe0f":                      "CH stuff ",
		"love \u2764\ufe0f it":                       "love \u2764 it",
		"1\ufe0f\u20e3 first":                        "1 first",
		"\U0001f44d\U0001f3fd ok":                    "\U0001f44d ok",
		"\U0001f468\u200d\U0001f469\u200d\U0001f467": "\U0001f468\U0001f469\U0001f467",
		"flag \U0001f1f8\U0001f1ea, dot \U0001f534":  "flag \U0001f1f8\U0001f1ea, dot \U0001f534",
	}
	for in, want := range cases {
		got := Clean(in)
		if got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
		// The point of Clean: both ways of measuring now agree.
		if g, wc := ansi.StringWidth(got), ansi.StringWidthWc(got); g != wc {
			t.Errorf("Clean(%q) = %q still measures %d by grapheme and %d by code point", in, got, g, wc)
		}
	}
	if got := CleanName("CH stuff \u270c\ufe0f"); got != "CH stuff" {
		t.Errorf("CleanName = %q", got)
	}
}

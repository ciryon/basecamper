package ui

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/bc"
	"github.com/ciryon/basecamper/internal/render"
)

// Theme is a colour palette.
type Theme struct {
	Name    string
	Accent  color.Color // focus, selection, own name
	Accent2 color.Color // mentions, unread
	Text    color.Color
	Dim     color.Color // secondary text
	Faint   color.Color // borders, rules
	SelBg   color.Color // selected row background
	Error   color.Color
	Good    color.Color
	People  []color.Color // author name colours
}

func colors(s ...string) []color.Color {
	out := make([]color.Color, len(s))
	for i, h := range s {
		out[i] = lipgloss.Color(h)
	}
	return out
}

var themes = map[string]Theme{
	"ember": {
		Name: "ember", Accent: lipgloss.Color("#FF8A4C"), Accent2: lipgloss.Color("#FFC857"),
		Text: lipgloss.Color("#E8E3DC"), Dim: lipgloss.Color("#9A938A"), Faint: lipgloss.Color("#544E47"),
		SelBg: lipgloss.Color("#3A2A20"), Error: lipgloss.Color("#FF5F56"), Good: lipgloss.Color("#8BD49C"),
		People: colors("#7FC8F8", "#C3A6FF", "#8BD49C", "#F6A6C1", "#FFD479", "#6FD8C8", "#F4978E", "#B5C99A"),
	},
	"moss": {
		Name: "moss", Accent: lipgloss.Color("#8FD694"), Accent2: lipgloss.Color("#E9C46A"),
		Text: lipgloss.Color("#E3E8E1"), Dim: lipgloss.Color("#8E9A8C"), Faint: lipgloss.Color("#465046"),
		SelBg: lipgloss.Color("#22332A"), Error: lipgloss.Color("#FF6B6B"), Good: lipgloss.Color("#8FD694"),
		People: colors("#7FC8F8", "#C3A6FF", "#F6A6C1", "#FFD479", "#6FD8C8", "#F4978E", "#FFB86B", "#A9D6E5"),
	},
	"dusk": {
		Name: "dusk", Accent: lipgloss.Color("#B79CFF"), Accent2: lipgloss.Color("#7FDBFF"),
		Text: lipgloss.Color("#E4E2EE"), Dim: lipgloss.Color("#9390A6"), Faint: lipgloss.Color("#4A4760"),
		SelBg: lipgloss.Color("#2B2745"), Error: lipgloss.Color("#FF6B8B"), Good: lipgloss.Color("#8BD49C"),
		People: colors("#FFB86B", "#8BD49C", "#F6A6C1", "#FFD479", "#6FD8C8", "#F4978E", "#7FC8F8", "#B5C99A"),
	},
}

// terminalTheme uses the terminal's own 16 colours, so it follows whatever
// theme the terminal has, also over SSH.
var terminalTheme = Theme{
	Name: "terminal", Accent: lipgloss.Color("4"), Accent2: lipgloss.Color("3"),
	Text: lipgloss.NoColor{}, Dim: lipgloss.Color("7"), Faint: lipgloss.Color("8"),
	SelBg: lipgloss.Color("8"), Error: lipgloss.Color("1"), Good: lipgloss.Color("2"),
	People: colors("6", "5", "2", "3", "14", "13", "10", "11"),
}

// omarchyPaths are where Omarchy keeps the active theme's palette.
func omarchyPaths() []string {
	home, _ := os.UserHomeDir()
	return []string{
		filepath.Join(home, ".local/state/omarchy/current/theme/colors.toml"),
		filepath.Join(home, ".config/omarchy/current/theme/colors.toml"),
	}
}

func mix(a, b color.Color, t float64) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	f := func(x, y uint32) uint8 { return uint8((float64(x)*(1-t) + float64(y)*t) / 257) }
	return color.RGBA{f(ar, br), f(ag, bg), f(ab, bb), 255}
}

// omarchyTheme builds a palette from Omarchy's colors.toml.
func omarchyTheme() (Theme, bool) {
	for _, p := range omarchyPaths() {
		var c map[string]string
		if _, err := toml.DecodeFile(p, &c); err != nil || c["foreground"] == "" || c["background"] == "" {
			continue
		}
		get := func(k, fallback string) color.Color {
			if v := c[k]; v != "" {
				return lipgloss.Color(v)
			}
			return lipgloss.Color(c[fallback])
		}
		fg, bg := get("foreground", ""), get("background", "")
		accent := get("accent", "color4")
		t := Theme{
			Name: "omarchy", Accent: accent, Accent2: get("color3", "foreground"),
			Text: fg, Dim: mix(fg, bg, 0.40), Faint: mix(fg, bg, 0.72),
			SelBg: mix(accent, bg, 0.75), Error: get("color1", "foreground"), Good: get("color2", "foreground"),
		}
		for _, k := range []string{"color6", "color5", "color2", "color3", "color4", "color14", "color13", "color10"} {
			t.People = append(t.People, get(k, "foreground"))
		}
		return t, true
	}
	return Theme{}, false
}

// ThemeByName returns the named palette. "auto" follows Omarchy's current
// theme when there is one here, and the terminal's colours otherwise.
func ThemeByName(name string) Theme {
	switch name {
	case "", "auto", "omarchy":
		if t, ok := omarchyTheme(); ok {
			return t
		}
		return terminalTheme
	case "terminal":
		return terminalTheme
	}
	if t, ok := themes[name]; ok {
		return t
	}
	return themes["ember"]
}

func (t Theme) fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
func (t Theme) text() lipgloss.Style            { return t.fg(t.Text) }
func (t Theme) dim() lipgloss.Style             { return t.fg(t.Dim) }
func (t Theme) faint() lipgloss.Style           { return t.fg(t.Faint) }
func (t Theme) accent() lipgloss.Style          { return t.fg(t.Accent) }

func (t Theme) person(id int64) color.Color {
	if id < 0 {
		id = -id
	}
	return t.People[int(id%int64(len(t.People)))]
}

func (t Theme) renderStyles() render.Styles {
	return render.Styles{
		Text:    t.text(),
		Link:    t.fg(t.Accent).Underline(true),
		Mention: t.fg(t.Accent2).Bold(true),
		Code:    t.fg(t.Accent2),
		Quote:   t.dim(),
		Chip:    t.fg(t.Accent2),
		Border:  t.faint(),
		Header:  t.fg(t.Accent).Bold(true),
	}
}

// fit truncates or pads s to exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	if pad := w - ansi.StringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// panel draws a titled rounded box of outer size w×h around lines.
func (t Theme) panel(title string, lines []string, w, h int, focused bool) string {
	if w < 4 || h < 3 {
		return ""
	}
	bc := t.faint()
	ts := t.dim().Bold(true)
	if focused {
		bc = t.accent()
		ts = t.accent().Bold(true)
	}
	inner := w - 2
	title = plainWidth(title)
	var b strings.Builder
	head := ""
	if title != "" {
		head = " " + ansi.Truncate(title, inner-4, "…") + " "
	}
	fill := inner - 1 - ansi.StringWidth(head)
	if fill < 0 {
		fill = 0
	}
	b.WriteString(bc.Render("╭─") + ts.Render(head) + bc.Render(strings.Repeat("─", fill)+"╮") + "\n")
	side := bc.Render("│")
	for i := 0; i < h-2; i++ {
		ln := ""
		if i < len(lines) {
			ln = plainWidth(lines[i])
		}
		b.WriteString(side + fit(ln, inner) + side + "\n")
	}
	b.WriteString(bc.Render("╰" + strings.Repeat("─", inner) + "╯"))
	return b.String()
}

// plainWidth is the last line of defence for text that did not come through
// the Basecamp client (what the user typed): see bc.Clean.
func plainWidth(s string) string { return bc.Clean(s) }

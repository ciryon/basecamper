package ui

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
)

// switcher is the jump-anywhere overlay.
type switcher struct {
	input  textinput.Model
	all    []item
	found  []item
	cursor int
}

func newSwitcher(m *Model) *switcher {
	in := textinput.New()
	in.Prompt = "› "
	in.Placeholder = "Jump to a ping, campfire or project…"
	st := in.Styles()
	st.Focused.Prompt = m.th.accent().Bold(true)
	st.Focused.Text = m.th.text()
	st.Focused.Placeholder = m.th.dim()
	in.SetStyles(st)
	in.SetWidth(44)
	in.Focus()
	s := &switcher{input: in}
	full := sidebar{all: true}
	full.build(m)
	for _, it := range full.items {
		if it.kind == itemRoom || it.kind == itemProject {
			s.all = append(s.all, it)
		}
	}
	s.filter()
	return s
}

// score ranks label against query: lower is better, -1 means no match.
func score(label, q string) int {
	label, q = strings.ToLower(label), strings.ToLower(q)
	if q == "" {
		return 0
	}
	if i := strings.Index(label, q); i >= 0 {
		if i == 0 || label[i-1] == ' ' {
			return i // word start
		}
		return 100 + i
	}
	// subsequence
	pos, gaps := 0, 0
	for _, r := range q {
		i := strings.IndexRune(label[pos:], r)
		if i < 0 {
			return -1
		}
		gaps += i
		pos += i + 1
	}
	return 1000 + gaps
}

func (s *switcher) filter() {
	q := strings.TrimSpace(s.input.Value())
	type hit struct {
		it item
		sc int
		i  int
	}
	var hits []hit
	for i, it := range s.all {
		if sc := score(it.label, q); sc >= 0 {
			hits = append(hits, hit{it, sc, i})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].sc != hits[b].sc {
			return hits[a].sc < hits[b].sc
		}
		return hits[a].i < hits[b].i
	})
	s.found = s.found[:0]
	for _, h := range hits {
		s.found = append(s.found, h.it)
	}
	if s.cursor >= len(s.found) {
		s.cursor = max(0, len(s.found)-1)
	}
}

func (s *switcher) view(th Theme) string {
	const w, rows = 50, 10
	lines := []string{" " + s.input.View(), th.faint().Render(strings.Repeat("─", w))}
	top := 0
	if s.cursor >= rows {
		top = s.cursor - rows + 1
	}
	for i := top; i < len(s.found) && i < top+rows; i++ {
		it := s.found[i]
		tag := "ping"
		if it.kind == itemProject {
			tag = "project"
		} else if it.room.Kind == 0 {
			tag = "campfire"
		}
		label := fit(it.label, w-12)
		if i == s.cursor {
			lines = append(lines, th.fg(th.Text).Background(th.SelBg).Bold(true).Render(fit(" "+label+" "+tag, w)))
		} else {
			lines = append(lines, " "+th.text().Render(label)+" "+th.dim().Render(tag))
		}
	}
	if len(s.found) == 0 {
		lines = append(lines, " "+th.dim().Render("No matches"))
	}
	for len(lines) < rows+2 {
		lines = append(lines, "")
	}
	lines = append(lines, th.dim().Render(" ↑↓ choose · enter open · esc close"))
	return th.panel("Jump to", lines, w+2, len(lines)+2, true)
}

// overlay draws box centred over base.
func overlay(base, box string, w, h int) string {
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	x, y := max(0, (w-bw)/2), max(0, (h-bh)/3)
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(box).X(x).Y(y).Z(1),
	).Render()
}

func helpBox(th Theme, note string) string {
	k := func(keys, what string) string {
		return " " + th.accent().Render(fit(keys, 16)) + th.text().Render(what)
	}
	h := func(s string) string { return " " + th.dim().Bold(true).Render(strings.ToUpper(s)) }
	lines := []string{
		h("Everywhere"),
		k("← →", "move between sidebar, messages and composer"),
		k("↑ ↓", "move within a list"),
		k("enter", "open what is selected"),
		k("esc", "go back"),
		k("ctrl+j", "jump to any ping, campfire or project"),
		k("/", "search the open conversation; enter keeps the search"),
		k("n  N", "older / newer match, fetching older messages as needed"),
		k("?  or  F1", "this help (F1 also works while typing)"),
		k("q  or  ctrl+c", "quit (ctrl+c while typing)"),
		"",
		h("Sidebar"),
		k("↑ ↓", "move within the section"),
		k("tab / shift+tab", "next / previous section"),
		k("●", "unread, or new since basecamper started"),
		k("r", "refresh now"),
		k("ctrl+l", "send pictures to the terminal again"),
		"",
		h("Messages"),
		k("↑ ↓", "select a message; ↑ at the top loads older ones"),
		k("pgup / pgdn", "move a screenful"),
		k("home / end", "oldest loaded / newest"),
		k("o", "open the selected message in the browser"),
		k("b", "react to the selected message (again takes it back)"),
		k("e", "edit the selected message, when it is yours"),
		k("d", "download its files to your Downloads folder"),
		k("y", "copy its link"),
		"",
		h("Composer"),
		k("enter", "send"),
		k("alt+enter", "new line"),
		k("@ then tab", "mention someone"),
		k("ctrl+o", "attach a file (or drag one onto the terminal)"),
		k("ctrl+v", "attach the picture or file on the clipboard"),
		k("↑", "from the first line: browse messages"),
		"",
		h("Project page"),
		k("← → ↑ ↓", "choose a tool"),
		k("enter", "open Campfire here; other tools open in the browser"),
	}
	lines = append(lines, "", th.dim().Render(" esc or ? to close")+th.faint().Render("   ·   "+note))
	return th.panel("Keys", lines, 72, len(lines)+2, true)
}

package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/bc"
)

// projectView is a project's page: its tools as a grid of cards.
type projectView struct {
	project bc.Project
	cursor  int
	cols    int // set by view; used for up/down movement
}

var toolGlyphs = map[string]string{
	"chat": "◉", "message_board": "✎", "todoset": "☑", "vault": "▤", "schedule": "◷",
	"questionnaire": "?", "kanban_board": "▦", "inbox": "✉",
}

var toolHints = map[string]string{
	"chat": "open here", "message_board": "posts", "todoset": "to-dos", "vault": "docs & files",
	"schedule": "events", "questionnaire": "check-ins", "kanban_board": "cards", "inbox": "email forwards",
}

const cardW, cardH = 24, 4

func (p *projectView) move(dx, dy int) (leftEdge bool) {
	n := len(p.project.Tools)
	if n == 0 {
		return dx < 0
	}
	cols := max(1, p.cols)
	if dx < 0 && p.cursor%cols == 0 {
		return true
	}
	next := p.cursor + dx + dy*cols
	if next >= 0 && next < n {
		p.cursor = next
	}
	return false
}

func (p *projectView) selected() (bc.Tool, bool) {
	if p.cursor < 0 || p.cursor >= len(p.project.Tools) {
		return bc.Tool{}, false
	}
	return p.project.Tools[p.cursor], true
}

func (p *projectView) view(m *Model, w, h int, focused bool) []string {
	th := m.th
	var out []string
	out = append(out, "")
	if d := strings.TrimSpace(p.project.Description); d != "" {
		for _, ln := range strings.Split(lipgloss.Wrap(d, w-4, ""), "\n") {
			out = append(out, "  "+th.dim().Render(ln))
		}
		out = append(out, "")
	}
	if len(p.project.Tools) == 0 {
		return append(out, "  "+th.dim().Render("This project has no tools enabled."))
	}
	p.cols = max(1, (w-2)/(cardW+1))
	var row []string
	flush := func() {
		if len(row) == 0 {
			return
		}
		joined := lipgloss.JoinHorizontal(lipgloss.Top, row...)
		for _, ln := range strings.Split(joined, "\n") {
			out = append(out, "  "+ln)
		}
		row = nil
	}
	for i, t := range p.project.Tools {
		sel := focused && i == p.cursor
		bcol, title := th.faint(), th.text().Bold(true)
		if sel {
			bcol, title = th.accent(), th.accent().Bold(true)
		}
		glyph := toolGlyphs[t.Name]
		if glyph == "" {
			glyph = "◇"
		}
		hint := toolHints[t.Name]
		if t.Name != "chat" {
			hint += " ↗"
		}
		inner := cardW - 4
		lines := []string{
			bcol.Render("╭" + strings.Repeat("─", cardW-2) + "╮"),
			bcol.Render("│") + " " + fit(th.fg(th.Accent2).Render(glyph)+" "+title.Render(ansi.Truncate(t.Title, inner-2, "…")), inner) + " " + bcol.Render("│"),
			bcol.Render("│") + " " + fit(th.dim().Render("  "+hint), inner) + " " + bcol.Render("│"),
			bcol.Render("╰" + strings.Repeat("─", cardW-2) + "╯"),
		}
		row = append(row, strings.Join(lines, "\n")+"\n", " ")
		if (i+1)%p.cols == 0 {
			flush()
		}
	}
	flush()
	if len(out) > h {
		out = out[:h]
	}
	return out
}

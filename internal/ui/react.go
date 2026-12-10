package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/bc"
)

// reactions are the quick choices, the ones Basecamp offers.
var reactions = []string{"👍", "👏", "👋", "❤️", "😂", "😊", "🎉"}

// boostSet is what is known about the reactions to one line.
type boostSet struct {
	count    int // the line's boost count when list was fetched
	list     []bc.Boost
	known    bool
	fetching bool
}

type boostsMsg struct {
	line  int64
	count int
	list  []bc.Boost
	err   error
}

type boostedMsg struct {
	line    int64
	boost   bc.Boost // the reaction added, when one was
	removed int64    // ID of the reaction taken back, when one was
	err     error
}

// loadBoosts fetches the reactions of lines whose count is new or changed.
func (m *Model) loadBoosts(c *chatView) tea.Cmd {
	var cmds []tea.Cmd
	for _, l := range c.lines {
		if l.ID <= 0 {
			continue
		}
		set := m.boosts[l.ID]
		if l.Boosts == 0 {
			if set != nil && set.count != 0 && !set.fetching {
				delete(m.boosts, l.ID)
				delete(c.cache, l.ID)
			}
			continue
		}
		if set == nil {
			set = &boostSet{}
			m.boosts[l.ID] = set
		}
		if set.fetching || (set.known && set.count == l.Boosts) {
			continue
		}
		set.fetching = true
		id, count, client := l.ID, l.Boosts, m.client
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			list, err := client.Boosts(ctx, id)
			return boostsMsg{line: id, count: count, list: list, err: err}
		})
	}
	return tea.Batch(cmds...)
}

// forgetBody makes the line's text be drawn again, wherever it is shown.
func (m *Model) forgetBody(lineID int64) {
	for _, c := range m.chats {
		delete(c.cache, lineID)
	}
}

// setBoosts records a line's reactions and count, in every open copy of it.
func (m *Model) setBoosts(lineID int64, list []bc.Boost) {
	m.boosts[lineID] = &boostSet{count: len(list), list: list, known: true}
	for _, c := range m.chats {
		for i := range c.lines {
			if c.lines[i].ID == lineID {
				c.lines[i].Boosts = len(list)
			}
		}
	}
	m.forgetBody(lineID)
}

// boostRow draws a line's reactions: each distinct one with how many gave
// it, yours standing out.
func (c *chatView) boostRow(l bc.Line, th Theme) string {
	set := c.boosts[l.ID]
	if set == nil || !set.known {
		return th.dim().Render(fmt.Sprintf("♥ %d", l.Boosts))
	}
	type group struct {
		content string
		n       int
		mine    bool
	}
	var groups []group
	for _, b := range set.list {
		at := -1
		for i := range groups {
			if groups[i].content == b.Content {
				at = i
			}
		}
		if at < 0 {
			groups = append(groups, group{content: b.Content})
			at = len(groups) - 1
		}
		groups[at].n++
		groups[at].mine = groups[at].mine || b.By.ID == c.meID
	}
	var parts []string
	for _, g := range groups {
		s := g.content
		if g.n > 1 {
			s += fmt.Sprintf(" %d", g.n)
		}
		if g.mine {
			parts = append(parts, th.accent().Bold(true).Render(s))
		} else {
			parts = append(parts, th.dim().Render(s))
		}
	}
	return strings.Join(parts, th.faint().Render("  "))
}

// ---- choosing a reaction ----

type reactPicker struct {
	line int64
	who  string
	cur  int
	in   textinput.Model // a reaction typed by hand
}

// startReact opens the reactions for the selected message.
func (m *Model) startReact() tea.Cmd {
	c := m.chat
	l, ok := c.selectedLine()
	switch {
	case !ok || l.ID <= 0:
		return nil
	case !c.canWrite:
		m.setStatus("Read-only here", true)
		return nil
	}
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "or type your own"
	in.CharLimit = 16 // Basecamp's limit for a boost
	st := in.Styles()
	st.Focused.Text = m.th.text()
	st.Focused.Placeholder = m.th.faint()
	in.SetStyles(st)
	in.SetWidth(20)
	c.react = &reactPicker{line: l.ID, who: l.Author.Name, in: in}
	return c.react.in.Focus()
}

func (m *Model) keyReact(msg tea.KeyPressMsg, k string) tea.Cmd {
	c := m.chat
	p := c.react
	typed := p.in.Value() != ""
	switch {
	case k == "esc":
		c.react = nil
	case k == "left" && !typed:
		p.cur = (p.cur + len(reactions) - 1) % len(reactions)
	case (k == "right" || k == "tab") && !typed:
		p.cur = (p.cur + 1) % len(reactions)
	case k == "enter":
		content := strings.TrimSpace(p.in.Value())
		if content == "" {
			content = reactions[p.cur]
		}
		c.react = nil
		return m.react(c.room, p.line, content)
	default:
		var cmd tea.Cmd
		p.in, cmd = p.in.Update(msg)
		return cmd
	}
	return nil
}

// react adds the reaction, or takes it back when you already gave it.
func (m *Model) react(room bc.Room, lineID int64, content string) tea.Cmd {
	client := m.client
	var mine int64
	if set := m.boosts[lineID]; set != nil {
		for _, b := range set.list {
			if b.By.ID == m.me.ID && b.Content == bc.Clean(content) {
				mine = b.ID
			}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if mine != 0 {
			return boostedMsg{line: lineID, removed: mine, err: client.Unboost(ctx, room, mine)}
		}
		b, err := client.Boost(ctx, room, lineID, content)
		b.Content = bc.Clean(b.Content)
		return boostedMsg{line: lineID, boost: b, err: err}
	}
}

// lines draws the reaction choices where the composer is.
func (p *reactPicker) lines(th Theme, w int, mine func(string) bool) []string {
	label := " react to " + ansi.Truncate(p.who, 24, "…") + " "
	hint := th.dim().Render("←→ choose · enter react · esc cancel")
	rule := th.accent().Render("──") + th.dim().Render(label) + hint + " " +
		th.accent().Render(strings.Repeat("─", max(0, w-3-ansi.StringWidth(label)-ansi.StringWidth(hint))))
	typed := p.in.Value() != ""
	var cells []string
	for i, r := range reactions {
		shown := bc.Clean(r)
		switch {
		case i == p.cur && !typed:
			cells = append(cells, th.accent().Bold(true).Render("["+shown+"]"))
		case mine(shown):
			cells = append(cells, " "+th.accent().Render(shown)+" ")
		default:
			cells = append(cells, " "+shown+" ")
		}
	}
	tail := p.in.View()
	if !typed && mine(bc.Clean(reactions[p.cur])) {
		tail = th.dim().Render("yours: enter takes it back")
	}
	return []string{rule, fit(" "+strings.Join(cells, " ")+th.faint().Render("  │  ")+tail, w)}
}

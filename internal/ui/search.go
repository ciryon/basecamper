package ui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/render"
)

// seekPages is how many older pages one n may fetch looking for a match.
const seekPages = 20

func newSearchInput(th Theme) *textinput.Model {
	in := textinput.New()
	in.Prompt = "/ "
	in.Placeholder = "search this conversation"
	st := in.Styles()
	st.Focused.Prompt = th.accent().Bold(true)
	st.Focused.Text = th.text()
	st.Focused.Placeholder = th.dim()
	in.SetStyles(st)
	return &in
}

func (c *chatView) isMatch(i int) bool {
	for _, m := range c.matches {
		if m == i {
			return true
		}
	}
	return false
}

// matchAt is the selected match's place among the matches, 1-based, 0 when
// the selection is not on one, and how many there are.
func (c *chatView) matchAt() (at, n int) {
	for i, li := range c.matches {
		if li == c.sel {
			at = i + 1
		}
	}
	return at, len(c.matches)
}

// rematch finds the lines containing the query again; lines come and go.
func (c *chatView) rematch() {
	c.matches = nil
	q := strings.ToLower(c.query)
	if q == "" {
		return
	}
	for i, l := range c.lines {
		text := strings.ToLower(l.Author.Name + "\n" + render.Strip(c.body(l, max(20, c.viewW-3), c.th)))
		if strings.Contains(text, q) {
			c.matches = append(c.matches, i)
		}
	}
}

// runSearch takes the query from the bar and selects the newest match at or
// before where the search began.
func (c *chatView) runSearch() {
	c.query = strings.TrimSpace(c.search.Value())
	c.rematch()
	if len(c.matches) == 0 {
		return
	}
	from := c.searchFrom
	if from < 0 {
		from = len(c.lines) - 1
	}
	pick := c.matches[len(c.matches)-1] // wrap to the newest
	for _, li := range c.matches {
		if li <= from {
			pick = li
		}
	}
	c.sel, c.inner = pick, 0
}

// stepMatch moves the selection to the nearest older (-1) or newer (1)
// match, going round at the ends. It reports whether it went round.
func (c *chatView) stepMatch(dir int) (wrapped bool) {
	n := len(c.matches)
	if n == 0 {
		return false
	}
	from := c.sel
	if from < 0 {
		from = len(c.lines)
	}
	pick := -1
	if dir < 0 {
		for _, li := range c.matches {
			if li < from {
				pick = li
			}
		}
		if pick < 0 {
			pick, wrapped = c.matches[n-1], true
		}
	} else {
		for i := n - 1; i >= 0; i-- {
			if c.matches[i] > from {
				pick = c.matches[i]
			}
		}
		if pick < 0 {
			pick, wrapped = c.matches[0], true
		}
	}
	c.sel, c.inner = pick, 0
	return wrapped
}

// highlight marks each place the query occurs in one drawn line.
func highlight(ln, query string, th Theme) string {
	plain := ansi.Strip(ln)
	low, q := strings.ToLower(plain), strings.ToLower(query)
	if q == "" || len(low) != len(plain) {
		return ln
	}
	st := lipgloss.NewStyle().Foreground(th.Accent2).Reverse(true).Bold(true)
	var ranges []lipgloss.Range
	for at := 0; ; {
		i := strings.Index(low[at:], q)
		if i < 0 {
			break
		}
		start := ansi.StringWidth(plain[:at+i])
		ranges = append(ranges, lipgloss.NewRange(start, start+ansi.StringWidth(plain[at+i:at+i+len(q)]), st))
		at += i + len(q)
	}
	return lipgloss.StyleRanges(ln, ranges...)
}

// startSearch opens the search bar for the open conversation.
func (m *Model) startSearch() tea.Cmd {
	c := m.chat
	cmd := m.setFocus(focusMessages)
	c.search = newSearchInput(m.th)
	c.searchFrom = c.sel
	c.query, c.matches, c.seeking = "", nil, 0
	return tea.Batch(cmd, c.search.Focus())
}

// endSearch forgets the search.
func (c *chatView) endSearch() {
	c.search, c.query, c.matches, c.seeking = nil, "", nil, 0
}

func (m *Model) keySearch(msg tea.KeyPressMsg, k string) tea.Cmd {
	c := m.chat
	switch k {
	case "esc":
		c.endSearch()
		c.sel, c.inner = min(c.searchFrom, len(c.lines)-1), 0
	case "enter":
		// Back to browsing, on the match; the search stays for n and N.
		c.search = nil
		switch {
		case c.query == "":
			c.endSearch()
		case len(c.matches) == 0:
			if c.more {
				return m.seekOlder()
			}
			m.setStatus("No match for "+c.query, true)
			c.endSearch()
		default:
			m.searchStatus(false)
		}
	case "up":
		c.stepMatch(-1)
	case "down":
		c.stepMatch(1)
	default:
		var cmd tea.Cmd
		*c.search, cmd = c.search.Update(msg)
		c.runSearch()
		return cmd
	}
	return nil
}

// searchNext steps to the next match the way the search runs, towards
// older messages (dir -1), or back (dir 1).
func (m *Model) searchNext(dir int) tea.Cmd {
	c := m.chat
	if c.query == "" {
		return nil
	}
	c.rematch()
	if dir < 0 && c.more && (len(c.matches) == 0 || (c.sel >= 0 && c.sel <= c.matches[0])) {
		return m.seekOlder() // past the oldest match loaded: look further back
	}
	if len(c.matches) == 0 {
		m.setStatus("No match for "+c.query, true)
		return nil
	}
	m.searchStatus(c.stepMatch(dir))
	return nil
}

// seekOlder fetches older messages until one matches.
func (m *Model) seekOlder() tea.Cmd {
	c := m.chat
	if c.seeking == 0 {
		c.seeking = seekPages
	}
	m.setStatus("Looking further back for "+c.query+"…", false)
	return m.loadOlder()
}

// sought carries on after an older page arrived during a search.
func (m *Model) sought(c *chatView, selID int64) tea.Cmd {
	c.rematch()
	at := len(c.lines)
	for i, l := range c.lines {
		if l.ID == selID {
			at = i
		}
	}
	found := -1
	for _, li := range c.matches {
		if li < at {
			found = li
		}
	}
	c.seeking--
	switch {
	case found >= 0:
		c.seeking = 0
		c.sel, c.inner = found, 0
		m.searchStatus(false)
	case c.more && c.seeking > 0 && m.chat == c:
		return m.loadOlder()
	case len(c.matches) == 0:
		c.seeking = 0
		m.setStatus("No match for "+c.query, true)
	default:
		c.seeking = 0
		note := "No older match"
		if c.more {
			note = "No match further back yet: n looks again"
		} else if c.stepMatch(-1) {
			note = "Search went round to the newest match"
		}
		m.setStatus(note, false)
	}
	return nil
}

func (m *Model) searchStatus(wrapped bool) {
	c := m.chat
	at, n := c.matchAt()
	s := fmt.Sprintf("/%s  %d of %d", c.query, at, n)
	if wrapped {
		s += " · went round"
	}
	m.setStatus(s, false)
}

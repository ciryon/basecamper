package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/bc"
	"github.com/ciryon/basecamper/internal/render"
)

// chatView is one open room: its lines, scroll position and draft.
type chatView struct {
	room       bc.Room
	lines      []bc.Line // oldest first; pending lines have negative IDs
	page       int       // oldest page loaded
	more       bool      // older pages exist
	loaded     bool
	fetching   bool // a page-1 poll is in flight
	older      bool // an older page is being fetched
	err        string
	sel        int              // selected line index while browsing messages; -1 = follow the bottom
	inner      int              // rows scrolled into the selected message when it is taller than the window
	search     *textinput.Model // non-nil while the search bar is open
	matches    []int            // indices of lines matching the query
	searchFrom int              // selection to return to on cancel
	th         Theme
	viewW      int // size of the transcript area at the last render
	viewH      int
	ta         textarea.Model
	canWrite   bool
	editing    int64               // ID of the line being edited in the composer; 0 = writing a new one
	draft      string              // what was in the composer before the edit began
	staged     []string            // files to send with the next enter
	picker     *filePicker         // non-nil while choosing a file to attach
	react      *reactPicker        // non-nil while choosing a reaction
	boosts     map[int64]*boostSet // reactions by line, shared with the model
	meID       int64

	cacheW int
	cache  map[int64]string
	imgs   map[int64][]imgRef // thumbnails in a rendered body
	images bool               // reserve room for thumbnails
	placed []placed           // where thumbnails landed at the last render
}

// imgRef is a thumbnail's row within a rendered body.
type imgRef struct {
	row int
	url string
}

func newChatView(room bc.Room, th Theme, canWrite bool) *chatView {
	ta := textarea.New()
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.DynamicHeight = true
	ta.MinHeight = 1
	ta.MaxHeight = 6
	ta.Placeholder = "Message " + roomLabel(room) + "…"
	st := ta.Styles()
	plain := lipgloss.NewStyle()
	st.Focused.Base, st.Blurred.Base = plain, plain
	st.Focused.CursorLine, st.Blurred.CursorLine = plain, plain
	st.Focused.Text, st.Blurred.Text = th.text(), th.dim()
	st.Focused.Placeholder, st.Blurred.Placeholder = th.dim(), th.faint()
	st.Focused.EndOfBuffer, st.Blurred.EndOfBuffer = plain, plain
	ta.SetStyles(st)
	ta.KeyMap.InsertNewline.SetEnabled(false) // enter sends; we insert newlines ourselves
	return &chatView{room: room, sel: -1, ta: ta, canWrite: canWrite, th: th, cache: map[int64]string{}}
}

// merge folds fetched lines into the view, keeping order and the selection.
func (c *chatView) merge(lines []bc.Line) (added int) {
	selID := int64(0)
	if c.sel >= 0 && c.sel < len(c.lines) {
		selID = c.lines[c.sel].ID
	}
	idx := make(map[int64]int, len(c.lines))
	for i, l := range c.lines {
		idx[l.ID] = i
	}
	for _, l := range lines {
		if i, ok := idx[l.ID]; ok {
			if c.lines[i].Content != l.Content || c.lines[i].Boosts != l.Boosts {
				delete(c.cache, l.ID)
			}
			c.lines[i] = l
			continue
		}
		c.lines = append(c.lines, l)
		added++
	}
	sort.SliceStable(c.lines, func(i, j int) bool {
		a, b := c.lines[i], c.lines[j]
		if (a.ID < 0) != (b.ID < 0) {
			return b.ID < 0 // pending lines last
		}
		if !a.At.Equal(b.At) {
			return a.At.Before(b.At)
		}
		return a.ID < b.ID
	})
	if selID != 0 {
		c.sel = -1
		for i, l := range c.lines {
			if l.ID == selID {
				c.sel = i
				break
			}
		}
	}
	return added
}

// prune drops lines that a fetched page should have held and does not:
// someone deleted them. A page speaks for the stretch of time it covers;
// the first page also for everything after it, and a last page for
// everything before. Lines newer than the fetch itself are left alone.
func (c *chatView) prune(page []bc.Line, n int, more bool, asked time.Time) {
	if asked.IsZero() || len(c.lines) == 0 {
		return
	}
	got := make(map[int64]bool, len(page))
	var oldest, newest time.Time
	for i, l := range page {
		got[l.ID] = true
		if i == 0 || l.At.Before(oldest) {
			oldest = l.At
		}
		if i == 0 || l.At.After(newest) {
			newest = l.At
		}
	}
	if len(page) == 0 && n > 1 {
		return // past the end: says nothing
	}
	cutoff := asked.Add(-10 * time.Second) // clocks differ a little
	selID := int64(0)
	if l, ok := c.selectedLine(); ok {
		selID = l.ID
	}
	kept := c.lines[:0]
	for _, l := range c.lines {
		covered := l.ID > 0 && !got[l.ID] && l.At.Before(cutoff) &&
			(n <= 1 || l.At.Before(newest)) &&
			(!more || len(page) == 0 || l.At.After(oldest))
		if covered {
			delete(c.cache, l.ID)
			continue
		}
		kept = append(kept, l)
	}
	if len(kept) == len(c.lines) {
		return
	}
	c.lines = kept
	if selID != 0 {
		c.sel = -1
		for i, l := range c.lines {
			if l.ID == selID {
				c.sel = i
			}
		}
		if c.sel < 0 && len(c.lines) > 0 {
			c.inner = 0
		}
	}
}

func (c *chatView) remove(id int64) {
	for i, l := range c.lines {
		if l.ID == id {
			c.lines = append(c.lines[:i], c.lines[i+1:]...)
			if c.sel >= len(c.lines) {
				c.sel = len(c.lines) - 1
			}
			return
		}
	}
}

func (c *chatView) selectedLine() (bc.Line, bool) {
	if c.sel < 0 || c.sel >= len(c.lines) {
		return bc.Line{}, false
	}
	return c.lines[c.sel], true
}

// overflow is how many rows of line i do not fit in the transcript area;
// 0 for messages that fit, which is nearly all of them.
func (c *chatView) overflow(i int) int {
	if i < 0 || i >= len(c.lines) || c.viewH <= 0 {
		return 0
	}
	rows := strings.Count(c.body(c.lines[i], c.viewW-3, c.th), "\n") + 1
	return max(0, rows-c.viewH)
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d kB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// body renders a line's content (cached per width).
func (c *chatView) body(l bc.Line, w int, th Theme) string {
	if c.cacheW != w || c.imgs == nil {
		c.cacheW, c.cache, c.imgs = w, map[int64]string{}, map[int64][]imgRef{}
	}
	if s, ok := c.cache[l.ID]; ok {
		return s
	}
	st := th.renderStyles()
	var parts []string
	if l.QuoteText != "" {
		q := ansi.Truncate(strings.Join(strings.Fields(l.QuoteText), " "), max(8, w-4-len(l.QuoteAuthor)), "…")
		parts = append(parts, th.dim().Render("▎ "+l.QuoteAuthor+": ")+th.dim().Italic(true).Render(q))
	}
	if strings.TrimSpace(l.Content) != "" {
		if l.Rich {
			parts = append(parts, render.HTML(l.Content, w, st))
		} else {
			parts = append(parts, render.Plain(l.Content, w, st))
		}
	}
	for _, a := range l.Attachments {
		icon := "▤ "
		if strings.HasPrefix(a.ContentType, "image/") {
			icon = "▣ "
		}
		chip := st.Chip
		if a.URL != "" {
			chip = chip.Hyperlink(a.URL)
		}
		parts = append(parts, chip.Render(icon+a.Name)+th.dim().Render("  "+humanSize(a.Size)))
		if c.images && isImage(a) {
			row := strings.Count(strings.Join(parts, "\n"), "\n") + 1
			c.imgs[l.ID] = append(c.imgs[l.ID], imgRef{row: row, url: a.URL})
			parts = append(parts, strings.Repeat("\n", thumbRows-1))
		}
	}
	if l.Boosts > 0 {
		parts = append(parts, c.boostRow(l, th))
	}
	if len(parts) == 0 {
		parts = append(parts, th.dim().Italic(true).Render("(empty)"))
	}
	s := strings.Join(parts, "\n")
	c.cache[l.ID] = s
	return s
}

func dayLabel(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(today):
		return "Today"
	case !t.Before(today.AddDate(0, 0, -1)):
		return "Yesterday"
	case t.Year() == now.Year():
		return t.Format("Monday 2 January")
	}
	return t.Format("Monday 2 January 2006")
}

// messages renders the transcript into exactly h rows of width w.
func (c *chatView) messages(m *Model, w, h int, focused bool) []string {
	th := m.th
	if h <= 0 {
		return nil
	}
	c.viewW, c.viewH = w, h
	center := func(s string) []string {
		out := make([]string, h)
		out[h/2] = lipgloss.PlaceHorizontal(w, lipgloss.Center, s)
		return out
	}
	if !c.loaded {
		if c.err != "" {
			return center(th.fg(th.Error).Render(ansi.Truncate(c.err, w-2, "…")))
		}
		return center(th.dim().Render("Loading messages…"))
	}
	if len(c.lines) == 0 {
		return center(th.dim().Render("No messages yet. Say something!"))
	}

	now := time.Now()
	bodyW := w - 3
	var rows []string
	var pending []placed // thumbnails, by row in rows
	c.placed = c.placed[:0]
	selTop, selBot := -1, -1
	if c.more {
		note := "↑ older messages"
		if c.older {
			note = "loading older messages…"
		}
		rows = append(rows, lipgloss.PlaceHorizontal(w, lipgloss.Center, th.dim().Render(note)))
	}
	var prev *bc.Line
	for i := range c.lines {
		l := c.lines[i]
		newDay := prev == nil || dayLabel(prev.At, now) != dayLabel(l.At, now)
		if newDay {
			label := " " + dayLabel(l.At, now) + " "
			side := max(2, (w-ansi.StringWidth(label))/2)
			rule := th.faint().Render(strings.Repeat("─", side))
			if len(rows) > 0 {
				rows = append(rows, "")
			}
			rows = append(rows, rule+th.dim().Render(label)+rule)
		}
		grouped := !newDay && prev != nil && prev.Author.ID == l.Author.ID &&
			l.At.Sub(prev.At) < 5*time.Minute && (prev.ID < 0) == (l.ID < 0)
		selected := focused && i == c.sel
		gutter := "  "
		if c.isMatch(i) {
			gutter = th.fg(th.Accent2).Render("▎") + " "
		}
		if selected {
			gutter = th.accent().Render("▌") + " "
			selTop = len(rows)
		}
		if !grouped {
			if selected {
				selTop = len(rows) + 1
			}
			rows = append(rows, "")
			name := th.fg(th.person(l.Author.ID)).Bold(true)
			if l.Author.ID == m.me.ID {
				name = th.accent().Bold(true)
			}
			stamp := l.At.Local().Format("15:04")
			if l.ID < 0 {
				stamp = "sending…"
			}
			face := ""
			if l.Author.Avatar != "" && m.avatars() {
				face = strings.Repeat(" ", avatarCols+1)
				pending = append(pending, placed{url: l.Author.Avatar, x: 2, y: len(rows), cols: avatarCols, rows: 1})
			}
			rows = append(rows, gutter+face+name.Render(l.Author.Name)+"  "+th.dim().Render(stamp))
		}
		body := c.body(l, bodyW, th)
		if l.ID < 0 {
			body = th.dim().Render(render.Strip(body))
		}
		for _, ref := range c.imgs[l.ID] {
			pending = append(pending, placed{url: ref.url, x: 2, y: len(rows) + ref.row})
		}
		for _, ln := range strings.Split(body, "\n") {
			rows = append(rows, gutter+ln)
		}
		if selected {
			selBot = len(rows)
		}
		prev = &c.lines[i]
	}
	rows = append(rows, "")

	// Window: follow the bottom unless a message is selected.
	top := len(rows) - h
	if selTop >= 0 {
		if selBot-selTop > h {
			// Taller than the window: scroll within it.
			top = selTop + max(0, min(c.inner, selBot-selTop-h))
		} else {
			top = selBot - h + min(3, h-(selBot-selTop)) // a little context below
			if c.sel == len(c.lines)-1 {
				top = len(rows) - h
			}
			if selTop-1 < top {
				top = selTop - 1
			}
		}
		if c.sel == 0 && selBot-selTop <= h {
			top = 0
		}
	}
	if top > len(rows)-h {
		top = len(rows) - h
	}
	if top < 0 {
		top = 0
	}
	out := make([]string, 0, h)
	for pad := h - len(rows); pad > 0; pad-- {
		out = append(out, "") // short transcripts sit at the bottom
	}
	for _, p := range pending {
		p.y += len(out) - top
		tall := thumbRows
		if p.rows > 0 {
			tall = p.rows
		}
		if p.y+tall > 0 && p.y < h {
			c.placed = append(c.placed, p)
		}
	}
	for i := top; i < len(rows) && len(out) < h; i++ {
		out = append(out, rows[i])
	}
	return out
}

// composer renders the input area: a rule and the textarea (or a notice).
func (c *chatView) composer(m *Model, w int, focused bool) []string {
	th := m.th
	rule := th.faint().Render(strings.Repeat("─", w))
	if focused {
		rule = th.accent().Render(strings.Repeat("─", w))
	}
	if c.search != nil {
		count := th.dim().Render("type to search loaded messages")
		if q := strings.TrimSpace(c.search.Value()); q != "" {
			count = th.fg(th.Error).Render("no matches")
			if n := len(c.matches); n > 0 {
				at := 0
				for i, li := range c.matches {
					if li == c.sel {
						at = i + 1
					}
				}
				count = th.fg(th.Accent2).Render(fmt.Sprintf("%d of %d", at, n))
			}
			if c.more {
				count += th.dim().Render(" · older messages not loaded")
			}
		}
		c.search.SetWidth(max(10, w-6-ansi.StringWidth(count)))
		return []string{th.accent().Render(strings.Repeat("─", w)), " " + fit(c.search.View(), w-3-ansi.StringWidth(count)) + " " + count}
	}
	if !c.canWrite {
		return []string{rule, " " + th.dim().Render("⊘ Read-only here — basecamper may only post in projects listed in write_allow")}
	}
	if c.picker != nil {
		return c.picker.lines(th, w)
	}
	if c.react != nil {
		return c.react.lines(th, w, func(content string) bool {
			if set := c.boosts[c.react.line]; set != nil {
				for _, b := range set.list {
					if b.By.ID == c.meID && b.Content == content {
						return true
					}
				}
			}
			return false
		})
	}
	if c.editing != 0 {
		label := " editing your message "
		hint := th.dim().Render("enter save · esc cancel")
		rule = th.fg(th.Accent2).Render("──") + th.fg(th.Accent2).Bold(true).Render(label) + hint + " " +
			th.fg(th.Accent2).Render(strings.Repeat("─", max(0, w-3-len(label)-ansi.StringWidth(hint))))
	}
	if q, ok := c.mentionQuery(); ok && focused {
		var names []string
		for i, p := range matchPeople(c.people(m.me), q) {
			if i == 0 {
				names = append(names, th.fg(th.Accent2).Bold(true).Render("@"+p.Name))
			} else if i < 5 {
				names = append(names, th.dim().Render("@"+p.Name))
			}
		}
		hint := th.dim().Render("no one here matches")
		if len(names) > 0 {
			hint = strings.Join(names, "  ") + th.dim().Render("   tab to complete")
		}
		label := " mention "
		rule = th.accent().Render("──") + th.dim().Render(label) + hint + " " +
			th.accent().Render(strings.Repeat("─", max(0, w-3-len(label)-ansi.StringWidth(hint))))
	}
	c.ta.SetWidth(w - 3)
	prompt := th.faint().Render("›")
	if focused {
		prompt = th.accent().Bold(true).Render("›")
	}
	out := []string{rule}
	for i, f := range c.staged {
		size := ""
		if fi, err := os.Stat(f); err == nil {
			size = "  " + humanSize(fi.Size())
		}
		row := " " + th.fg(th.Accent2).Render("▤ ") + th.text().Render(ansi.Truncate(filepath.Base(f), max(8, w-40), "…")) + th.dim().Render(size)
		if i == len(c.staged)-1 {
			row += th.dim().Render("   enter sends · esc removes")
		}
		out = append(out, fit(row, w))
	}
	for i, ln := range strings.Split(c.ta.View(), "\n") {
		if i == 0 {
			out = append(out, " "+prompt+" "+ln)
		} else {
			out = append(out, "   "+ln)
		}
	}
	return out
}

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

// runSearch finds the lines containing the query and selects the newest.
func (c *chatView) runSearch() {
	c.matches = nil
	q := strings.ToLower(strings.TrimSpace(c.search.Value()))
	if q == "" {
		return
	}
	for i, l := range c.lines {
		text := strings.ToLower(l.Author.Name + "\n" + render.Strip(c.body(l, max(20, c.viewW-3), c.th)))
		if strings.Contains(text, q) {
			c.matches = append(c.matches, i)
		}
	}
	if n := len(c.matches); n > 0 {
		c.sel, c.inner = c.matches[n-1], 0
	}
}

// stepMatch moves the selection to the previous (-1) or next (1) match.
func (c *chatView) stepMatch(dir int) {
	if len(c.matches) == 0 {
		return
	}
	at := -1
	for i, li := range c.matches {
		if li == c.sel {
			at = i
		}
	}
	at = max(0, min(len(c.matches)-1, at+dir))
	c.sel, c.inner = c.matches[at], 0
}

package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/bc"
)

type itemKind int

const (
	itemHeader itemKind = iota
	itemRoom
	itemProject
	itemMore // "show older pings" toggle
)

// item is one row of the sidebar (and one candidate in the switcher).
type item struct {
	kind    itemKind
	label   string
	section string // itemMore: which section it expands
	room    bc.Room
	project bc.Project
}

func (it item) key() string {
	switch it.kind {
	case itemRoom:
		return "r" + it.room.Key()
	case itemProject:
		return fmt.Sprintf("p%d", it.project.ID)
	case itemMore:
		return "more" + it.section
	}
	return "h" + it.label
}

type sidebar struct {
	items  []item
	cursor int
	top    int
	// expanded sections show every room; otherwise only recently active ones.
	expanded map[string]bool
	all      bool // ignore folding entirely (used to list everything for the switcher)
}

const (
	recentPing = 30 * 24 * time.Hour
	minPings   = 6
)

// roomLabel is how a room is named in lists.
func roomLabel(r bc.Room) string {
	if r.Kind == bc.Ping {
		return r.Title
	}
	t := strings.TrimSpace(r.Title)
	if t == "" || strings.EqualFold(t, "Campfire") || strings.EqualFold(t, "Chat") || t == r.Project {
		return r.Project
	}
	return r.Project + " · " + t
}

// build assembles the rows, keeping the cursor on the same entry.
func (s *sidebar) build(m *Model) {
	prev := ""
	if s.cursor < len(s.items) {
		prev = s.items[s.cursor].key()
	}
	byActivity := func(rooms []bc.Room) []bc.Room {
		out := append([]bc.Room(nil), rooms...)
		sort.SliceStable(out, func(i, j int) bool {
			ui, uj := m.isUnread(out[i]), m.isUnread(out[j])
			if ui != uj {
				return ui
			}
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		})
		return out
	}
	var items []item
	now := time.Now()
	y, mo, d := now.Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	openKey := m.openKey()
	// section adds a header and its rooms; rooms that are not fresh fold
	// behind a toggle row unless the section is expanded.
	section := func(name string, rooms []bc.Room, fresh func(i int, r bc.Room) bool, foldLabel string) {
		if len(rooms) == 0 {
			return
		}
		items = append(items, item{kind: itemHeader, label: name})
		sorted := byActivity(rooms)
		open := s.all || s.expanded[name]
		hidden := 0
		for i, r := range sorted {
			if open || fresh(i, r) || m.isUnread(r) || "r"+r.Key() == openKey {
				items = append(items, item{kind: itemRoom, label: roomLabel(r), room: r})
			} else {
				hidden++
			}
		}
		switch {
		case s.all:
		case hidden > 0:
			items = append(items, item{kind: itemMore, section: name, label: fmt.Sprintf("▾ %d %s", hidden, foldLabel)})
		case open:
			items = append(items, item{kind: itemMore, section: name, label: "▴ show fewer"})
		}
	}
	section("Pings", m.pings, func(i int, r bc.Room) bool {
		return i < minPings || now.Sub(r.UpdatedAt) <= recentPing
	}, "older pings")
	section("Campfires", m.campfires, func(_ int, r bc.Room) bool {
		return !r.UpdatedAt.Before(midnight)
	}, "quiet today")
	if len(m.projects) > 0 {
		items = append(items, item{kind: itemHeader, label: "Projects"})
		ps := append([]bc.Project(nil), m.projects...)
		sort.SliceStable(ps, func(i, j int) bool {
			if ps[i].Starred != ps[j].Starred {
				return ps[i].Starred
			}
			return strings.ToLower(ps[i].Name) < strings.ToLower(ps[j].Name)
		})
		for _, p := range ps {
			items = append(items, item{kind: itemProject, label: p.Name, project: p})
		}
	}
	s.items = items
	s.cursor = 0
	for i, it := range items {
		if it.key() == prev {
			s.cursor = i
			break
		}
	}
	s.clamp(1)
}

// bounds returns the first and last row of the section the cursor is in.
func (s *sidebar) bounds() (lo, hi int) {
	lo, hi = s.cursor, s.cursor
	for lo > 0 && s.items[lo-1].kind != itemHeader {
		lo--
	}
	for hi < len(s.items)-1 && s.items[hi+1].kind != itemHeader {
		hi++
	}
	return lo, hi
}

// clamp moves the cursor off headers, in direction dir.
func (s *sidebar) clamp(dir int) {
	if len(s.items) == 0 {
		s.cursor = 0
		return
	}
	if s.cursor < 0 {
		s.cursor = 0
	}
	if s.cursor >= len(s.items) {
		s.cursor = len(s.items) - 1
	}
	for i := 0; i < len(s.items) && s.items[s.cursor].kind == itemHeader; i++ {
		s.cursor += dir
		if s.cursor < 0 || s.cursor >= len(s.items) {
			dir = -dir
			s.cursor += 2 * dir
		}
	}
}

// move steps the cursor by d rows, staying inside the current section;
// tab is what crosses sections.
func (s *sidebar) move(d int) {
	if len(s.items) == 0 {
		return
	}
	lo, hi := s.bounds()
	s.cursor = max(lo, min(hi, s.cursor+d))
}

// jumpSection moves to the first row of the next (dir=1) or previous section.
func (s *sidebar) jumpSection(dir int) {
	var heads []int
	for i, it := range s.items {
		if it.kind == itemHeader {
			heads = append(heads, i)
		}
	}
	if len(heads) == 0 {
		return
	}
	cur := 0
	for i, h := range heads {
		if h < s.cursor {
			cur = i
		}
	}
	cur = (cur + dir + len(heads)) % len(heads)
	s.cursor = heads[cur] + 1
	s.clamp(1)
}

func (s *sidebar) selected() (item, bool) {
	if s.cursor < 0 || s.cursor >= len(s.items) || s.items[s.cursor].kind == itemHeader {
		return item{}, false
	}
	return s.items[s.cursor], true
}

// selectKey puts the cursor on the entry with the given key.
func (s *sidebar) selectKey(k string) {
	for i, it := range s.items {
		if it.key() == k {
			s.cursor = i
			return
		}
	}
}

func ago(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case t.Year() == now.Year():
		return t.Local().Format("2 Jan")
	}
	return t.Local().Format("Jan 06")
}

func (s *sidebar) view(m *Model, w, h int, focused bool) []string {
	th := m.th
	if len(s.items) == 0 {
		msg := "Loading…"
		if !m.loading {
			msg = "Nothing here"
		}
		return []string{"", " " + th.dim().Render(msg)}
	}
	// Keep the cursor in view, with the section header visible when possible.
	if s.cursor < s.top+1 {
		s.top = s.cursor - 1
	}
	if s.cursor >= s.top+h {
		s.top = s.cursor - h + 1
	}
	if s.top > len(s.items)-h {
		s.top = len(s.items) - h
	}
	if s.top < 0 {
		s.top = 0
	}
	now := time.Now()
	openKey := m.openKey()
	var out []string
	for i := s.top; i < len(s.items) && len(out) < h; i++ {
		it := s.items[i]
		if it.kind == itemHeader {
			rule := strings.Repeat("─", max(0, w-len(it.label)-3))
			out = append(out, " "+th.dim().Bold(true).Render(strings.ToUpper(it.label))+" "+th.faint().Render(rule))
			continue
		}
		if it.kind == itemMore {
			row := "   " + fit(it.label, w-4)
			if i == s.cursor && focused {
				out = append(out, th.fg(th.Text).Background(th.SelBg).Render(fit(row, w)))
			} else {
				out = append(out, th.dim().Render(row))
			}
			continue
		}
		mark, right := " ", ""
		unread := false
		switch it.kind {
		case itemRoom:
			unread = m.isUnread(it.room)
			right = ago(it.room.UpdatedAt, now)
		case itemProject:
			if it.project.Starred {
				right = "★"
			}
		}
		if unread {
			mark = "●"
		}
		isOpen := it.key() == openKey
		labelW := w - 4 - ansi.StringWidth(right)
		label := fit(it.label, max(1, labelW))
		selected := i == s.cursor
		switch {
		case selected && focused:
			row := " " + mark + " " + label + " " + right
			out = append(out, th.fg(th.Text).Background(th.SelBg).Bold(true).Render(fit(row, w)))
		default:
			ls := th.text()
			if isOpen {
				ls = th.accent().Bold(true)
			} else if unread {
				ls = th.text().Bold(true)
			} else if it.kind == itemRoom && now.Sub(it.room.UpdatedAt) > 30*24*time.Hour {
				ls = th.dim()
			}
			lead := " "
			if selected {
				lead = th.accent().Render("›")
			}
			out = append(out, lead+th.fg(th.Accent2).Render(mark)+" "+ls.Render(label)+" "+th.dim().Render(right))
		}
	}
	return out
}

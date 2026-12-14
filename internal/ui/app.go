// Package ui is basecamper's terminal interface.
package ui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/bc"
	"github.com/ciryon/basecamper/internal/render"
)

type focus int

const (
	focusSidebar focus = iota
	focusMessages
	focusComposer
	focusProject
)

const (
	pollEvery    = 4 * time.Second
	idleAfter    = 2 * time.Minute
	idlePoll     = 30 * time.Second
	sidebarEvery = 30 * time.Second
	narrowBelow  = 72
	innerStep    = 4 // rows per key press when scrolling inside a tall message
)

// Model is the root Bubble Tea model.
type Model struct {
	client bc.Client
	allow  []int64
	th     Theme
	theme  string // configured theme name
	w, h   int

	// DownloadDir is where attachments are saved.
	DownloadDir string
	// Avatars shows people's pictures next to their names, where the
	// terminal can draw real pictures.
	Avatars bool
	// Images turns on picture thumbnails in chats.
	Images       bool
	thumbs       map[string]*thumb
	cellW, cellH int // pixel size of a terminal cell, when known
	imgs         []tea.Image
	boosts       map[int64]*boostSet // reactions by line ID
	imgProto     string              // how the terminal draws pictures, once known
	imgGen       int                 // bumped to send pictures to the terminal again
	mainX        int                 // column where the main panel starts

	me        bc.Person
	projects  []bc.Project
	campfires []bc.Room
	pings     []bc.Room
	unread    map[string]int
	seen      map[string]time.Time // room key -> activity time already seen here
	loading   bool
	loadedAt  time.Time
	baselined bool

	focus    focus
	side     sidebar
	chat     *chatView
	chats    map[string]*chatView
	proj     *projectView
	switcher *switcher
	help     bool

	status    string
	statusErr bool
	statusAt  time.Time
	lastInput time.Time
	lastPoll  time.Time
	nextTemp  int64
	lastDir   string // folder the last attached file came from
}

// New builds the model. allow is the write_allow list (empty = unrestricted).
func New(client bc.Client, allow []int64, theme string) *Model {
	return &Model{
		client: client, allow: allow, th: ThemeByName(theme), theme: theme,
		thumbs: map[string]*thumb{}, boosts: map[int64]*boostSet{}, DownloadDir: downloadDir(),
		unread: map[string]int{}, seen: map[string]time.Time{}, chats: map[string]*chatView{},
		loading: true, lastInput: time.Now(), nextTemp: -1,
	}
}

// ---- messages and commands ----

type sidebarMsg struct {
	me        bc.Person
	projects  []bc.Project
	campfires []bc.Room
	pings     []bc.Room
	unread    map[string]int
	err       error
}

type linesMsg struct {
	key   string
	page  int
	lines []bc.Line
	more  bool
	asked time.Time // when the fetch started
	err   error
}

type postedMsg struct {
	key    string
	tempID int64
	text   string
	file   string // set when the post was a file upload
	line   bc.Line
	err    error
}

type tickMsg time.Time

type openedMsg struct{ err error }

type readMsg struct{ err error }

func tick() tea.Cmd {
	return tea.Tick(pollEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) refresh() tea.Cmd {
	c := m.client
	haveMe := m.me.ID != 0
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		var out sidebarMsg
		var mu sync.Mutex
		var wg sync.WaitGroup
		fail := func(err error) {
			mu.Lock()
			if err != nil && out.err == nil {
				out.err = err
			}
			mu.Unlock()
		}
		run := func(f func() error) {
			wg.Add(1)
			go func() { defer wg.Done(); fail(f()) }()
		}
		if !haveMe { // who we are does not change
			run(func() (err error) { out.me, err = c.Me(ctx); return })
		}
		run(func() (err error) { out.projects, err = c.Projects(ctx); return })
		run(func() (err error) { out.campfires, err = c.Campfires(ctx); return })
		run(func() (err error) { out.pings, err = c.Pings(ctx); return })
		run(func() (err error) { out.unread, err = c.Unreads(ctx); return })
		wg.Wait()
		return out
	}
}

func (m *Model) fetchLines(room bc.Room, page int) tea.Cmd {
	c := m.client
	return func() tea.Msg {
		asked := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		lines, more, err := c.Lines(ctx, room, page)
		return linesMsg{key: room.Key(), page: page, lines: lines, more: more, asked: asked, err: err}
	}
}

func (m *Model) post(room bc.Room, text string, tempID int64) tea.Cmd {
	content, isHTML := compose(text, m.chat.people(m.me), false)
	c := m.client
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	uuid := hex.EncodeToString(b)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		line, err := c.Post(ctx, room, content, isHTML, uuid)
		return postedMsg{key: room.Key(), tempID: tempID, text: text, line: line, err: err}
	}
}

// openURL copies the link and, when a desktop is present, opens the browser.
func openURL(url string) tea.Cmd {
	copyCmd := tea.SetClipboard(url)
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return copyCmd
	}
	return tea.Batch(copyCmd, func() tea.Msg {
		return openedMsg{err: exec.Command("xdg-open", url).Start()}
	})
}

// markRead tells Basecamp the room was read, when Basecamp thinks it was not.
func (m *Model) markRead(r bc.Room) tea.Cmd {
	circle := fmt.Sprintf("circle/%d", r.BucketID)
	if m.unread[r.Key()] == 0 && (r.Kind != bc.Ping || m.unread[circle] == 0) {
		return nil
	}
	delete(m.unread, r.Key())
	if r.Kind == bc.Ping {
		delete(m.unread, circle)
	}
	c := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return readMsg{err: c.MarkRead(ctx, r)}
	}
}

// ---- state helpers ----

func (m *Model) setStatus(s string, isErr bool) {
	m.status, m.statusErr, m.statusAt = s, isErr, time.Now()
}

func (m *Model) openKey() string {
	switch {
	case m.chat != nil:
		return "r" + m.chat.room.Key()
	case m.proj != nil:
		return fmt.Sprintf("p%d", m.proj.project.ID)
	}
	return ""
}

func (m *Model) isUnread(r bc.Room) bool {
	if m.chat != nil && m.chat.room.Key() == r.Key() {
		return false
	}
	if s, ok := m.seen[r.Key()]; ok {
		return r.UpdatedAt.After(s)
	}
	return listed(m.unread, r)
}

// listed reports whether Basecamp's own unread list names the room.
func listed(unread map[string]int, r bc.Room) bool {
	return unread[r.Key()] > 0 || (r.Kind == bc.Ping && unread[fmt.Sprintf("circle/%d", r.BucketID)] > 0)
}

// unreadCount is the number of pings and campfires with unread messages.
func (m *Model) unreadCount() int {
	n := 0
	for _, rs := range [][]bc.Room{m.pings, m.campfires} {
		for _, r := range rs {
			if m.isUnread(r) {
				n++
			}
		}
	}
	return n
}

func (m *Model) setFocus(f focus) tea.Cmd {
	if m.chat == nil && (f == focusMessages || f == focusComposer) {
		f = focusSidebar
	}
	if m.proj == nil && f == focusProject {
		f = focusSidebar
	}
	if f == focusComposer && !m.chat.canWrite {
		f = focusMessages
	}
	m.focus = f
	if m.chat == nil {
		return nil
	}
	if f != focusMessages {
		m.chat.sel = -1
	} else if m.chat.sel < 0 {
		m.chat.sel = len(m.chat.lines) - 1
		m.chat.inner = m.chat.overflow(m.chat.sel)
	}
	if f == focusComposer {
		return m.chat.ta.Focus()
	}
	m.chat.ta.Blur()
	return nil
}

func (m *Model) openRoom(r bc.Room) tea.Cmd {
	c, ok := m.chats[r.Key()]
	if !ok {
		c = newChatView(r, m.th, bc.CanWrite(r, m.allow))
		c.images = m.Images
		c.boosts = m.boosts
		m.chats[r.Key()] = c
	}
	if m.chat != nil && m.chat != c {
		m.chat.ta.Blur()
	}
	c.room = r
	m.chat, m.proj = c, nil
	m.seen[r.Key()] = r.UpdatedAt
	m.side.build(m)
	m.side.selectKey("r" + r.Key())
	cmds := []tea.Cmd{m.setFocus(focusComposer), m.markRead(r)}
	if !c.fetching {
		c.fetching = true
		cmds = append(cmds, m.fetchLines(r, 1))
	}
	return tea.Batch(cmds...)
}

func (m *Model) openProject(p bc.Project) tea.Cmd {
	if m.chat != nil {
		m.chat.ta.Blur()
	}
	m.chat, m.proj = nil, &projectView{project: p}
	m.side.selectKey(fmt.Sprintf("p%d", p.ID))
	return m.setFocus(focusProject)
}

func (m *Model) openItem(it item) tea.Cmd {
	switch it.kind {
	case itemRoom:
		return m.openRoom(it.room)
	case itemProject:
		return m.openProject(it.project)
	case itemMore:
		if m.side.expanded == nil {
			m.side.expanded = map[string]bool{}
		}
		m.side.expanded[it.section] = !m.side.expanded[it.section]
		m.side.build(m)
		if m.side.expanded[it.section] {
			m.side.selectKey(it.key()) // stay on the toggle, now "show fewer"
		}
	}
	return nil
}

// followTheme picks up a changed Omarchy theme while running.
func (m *Model) followTheme() {
	if m.theme != "" && m.theme != "auto" && m.theme != "omarchy" {
		return
	}
	th := ThemeByName(m.theme)
	if fmt.Sprint(th) == fmt.Sprint(m.th) {
		return
	}
	m.th = th
	for _, c := range m.chats {
		c.th, c.cache = th, map[int64]string{}
	}
}

// ---- tea.Model ----

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.refresh(), tick()}
	if m.Images {
		cmds = append(cmds, tea.RequestImageSupport)
	}
	return tea.Batch(cmds...)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil

	case sidebarMsg:
		m.loading = false
		m.loadedAt = time.Now()
		if msg.err != nil {
			m.setStatus(errText(msg.err), true)
			if msg.projects == nil && msg.campfires == nil && msg.pings == nil {
				return m, nil
			}
		}
		if msg.me.ID != 0 {
			m.me = msg.me
		}
		if msg.projects != nil {
			m.projects = msg.projects
		}
		if msg.campfires != nil {
			m.campfires = msg.campfires
		}
		if msg.pings != nil {
			m.pings = msg.pings
		}
		if msg.unread != nil {
			// A room Basecamp listed as unread and no longer does was read
			// somewhere else, on the phone say.
			for _, rs := range [][]bc.Room{m.campfires, m.pings} {
				for _, r := range rs {
					if listed(m.unread, r) && !listed(msg.unread, r) && r.UpdatedAt.After(m.seen[r.Key()]) {
						m.seen[r.Key()] = r.UpdatedAt
					}
				}
			}
			m.unread = msg.unread
		}
		if !m.baselined && msg.err == nil {
			// Rooms Basecamp does not call unread count as seen from now on, so
			// later activity lights them up.
			m.baselined = true
			for _, rs := range [][]bc.Room{m.campfires, m.pings} {
				for _, r := range rs {
					if _, ok := m.seen[r.Key()]; !ok && !m.isUnread(r) {
						m.seen[r.Key()] = r.UpdatedAt
					}
				}
			}
		}
		m.side.build(m)
		if m.chat != nil {
			// New messages in the conversation on screen are read already.
			return m, m.markRead(m.chat.room)
		}
		return m, nil

	case readMsg:
		if msg.err != nil {
			m.setStatus("Could not mark as read on Basecamp: "+errText(msg.err), true)
		}
		return m, nil

	case linesMsg:
		c, ok := m.chats[msg.key]
		if !ok {
			return m, nil
		}
		if msg.page <= 1 {
			c.fetching = false
		} else {
			c.older = false
		}
		if msg.err != nil {
			c.err = errText(msg.err)
			if c.loaded {
				m.setStatus(c.err, true)
			}
			return m, nil
		}
		c.err = ""
		c.prune(msg.lines, msg.page, msg.more, msg.asked)
		c.merge(msg.lines)
		if !c.loaded || msg.page > c.page {
			c.more = msg.more
			c.page = max(c.page, msg.page, 1)
		}
		c.loaded = true
		if n := len(c.lines); n > 0 && m.chat == c {
			if t := c.lines[n-1].At; t.After(m.seen[msg.key]) {
				m.seen[msg.key] = t
			}
		}
		c.meID = m.me.ID
		return m, tea.Batch(m.loadImages(c), m.loadBoosts(c))

	case boostsMsg:
		set := m.boosts[msg.line]
		if set == nil {
			return m, nil
		}
		set.fetching = false
		if msg.err == nil {
			set.list, set.count, set.known = msg.list, msg.count, true
			m.forgetBody(msg.line)
		}
		return m, nil

	case boostedMsg:
		if msg.err != nil {
			m.setStatus("Reaction not saved: "+errText(msg.err), true)
			return m, nil
		}
		var list []bc.Boost
		if set := m.boosts[msg.line]; set != nil {
			for _, b := range set.list {
				if b.ID != msg.removed {
					list = append(list, b)
				}
			}
		}
		if msg.removed == 0 {
			list = append(list, msg.boost)
		}
		m.setBoosts(msg.line, list)
		return m, nil

	case imageMsg:
		if t := m.thumbs[msg.url]; t != nil {
			t.img, t.failed = msg.img, msg.err != nil
		}
		return m, nil

	case tea.ImageSupportMsg:
		m.cellW, m.cellH = msg.CellWidth, msg.CellHeight
		m.imgProto = msg.Protocol.String()
		return m, nil

	case postedMsg:
		c, ok := m.chats[msg.key]
		if !ok {
			return m, nil
		}
		c.remove(msg.tempID)
		if msg.err != nil {
			if errors.Is(msg.err, bc.ErrReadOnly) {
				m.setStatus("Not sent: "+msg.err.Error(), true)
			} else {
				m.setStatus("Not sent: "+errText(msg.err), true)
			}
			if msg.file != "" {
				c.stage(msg.file) // keep the file for another try
			} else if strings.TrimSpace(c.ta.Value()) == "" && c.editing == 0 {
				c.ta.SetValue(msg.text) // give the text back for another try
			}
			return m, nil
		}
		c.merge([]bc.Line{msg.line})
		m.seen[msg.key] = msg.line.At
		if msg.file != "" {
			m.setStatus("Sent "+filepath.Base(msg.file), false)
			dropPasted(msg.file)
			return m, m.loadImages(c)
		}
		return m, nil

	case editedMsg:
		c, ok := m.chats[msg.key]
		if !ok {
			return m, nil
		}
		if msg.err != nil {
			m.setStatus("Not saved: "+errText(msg.err), true)
			if c.editing == 0 && strings.TrimSpace(c.ta.Value()) == "" {
				c.editing = msg.id // back into the edit, with the text
				c.ta.SetValue(msg.text)
			}
			return m, nil
		}
		c.merge([]bc.Line{msg.line})
		delete(c.cache, msg.line.ID)
		m.setStatus("Message edited", false)
		return m, nil

	case savedMsg:
		switch {
		case msg.err != nil:
			m.setStatus("Download failed: "+errText(msg.err), true)
		case len(msg.paths) == 1:
			m.setStatus("Saved "+tildePath(msg.paths[0]), false)
		default:
			m.setStatus(fmt.Sprintf("Saved %d files to %s", len(msg.paths), tildePath(filepath.Dir(msg.paths[0]))), false)
		}
		return m, nil

	case tea.PasteMsg:
		// A file dragged onto the terminal arrives as its path, pasted.
		if m.canAttach() {
			if files := droppedFiles(msg.Content); len(files) > 0 {
				m.chat.stage(files...)
				return m, m.setFocus(focusComposer)
			}
		}
		// A pasted picture or file arrives as nothing, or as its bytes, which
		// must never be typed into a message: attach it instead.
		if strings.TrimSpace(msg.Content) == "" || notText(msg.Content) {
			if !m.canAttach() {
				if msg.Content != "" {
					m.setStatus("That paste was a file, not text", true)
				}
				return m, nil
			}
			return m, m.attachPasted(msg.Content, false)
		}
		if clean := cleanPaste(msg.Content); clean != msg.Content {
			return m.Update(tea.PasteMsg{Content: clean})
		}

	case clipMsg:
		c := m.chat
		if c == nil || c.room.Key() != msg.key {
			for _, f := range msg.files {
				dropPasted(f)
			}
			return m, nil
		}
		switch {
		case msg.err != nil:
			m.setStatus("Nothing attached: "+errText(msg.err)+" (ctrl+o picks a file)", true)
		case len(msg.files) > 0:
			c.stage(msg.files...)
			return m, m.setFocus(focusComposer)
		case msg.text != "":
			c.ta.InsertString(msg.text)
		}
		return m, nil

	case openedMsg:
		if msg.err != nil {
			m.setStatus("Link copied (no browser here)", false)
		}
		return m, nil

	case tickMsg:
		cmds := []tea.Cmd{tick()}
		m.followTheme()
		now := time.Time(msg)
		every := pollEvery
		if now.Sub(m.lastInput) > idleAfter {
			every = idlePoll
		}
		if c := m.chat; c != nil && !c.fetching && now.Sub(m.lastPoll) >= every-time.Second {
			c.fetching = true
			m.lastPoll = now
			cmds = append(cmds, m.fetchLines(c.room, 1))
		}
		if !m.loading && now.Sub(m.loadedAt) >= sidebarEvery {
			m.loading = true
			cmds = append(cmds, m.refresh())
		}
		return m, tea.Batch(cmds...)

	case tea.KeyPressMsg:
		m.lastInput = time.Now()
		return m, m.key(msg)
	}

	// Anything else (paste, cursor blink) belongs to the focused input.
	if m.switcher != nil {
		var cmd tea.Cmd
		m.switcher.input, cmd = m.switcher.input.Update(msg)
		m.switcher.filter()
		return m, cmd
	}
	if m.chat != nil && m.chat.react != nil {
		var cmd tea.Cmd
		m.chat.react.in, cmd = m.chat.react.in.Update(msg)
		return m, cmd
	}
	if m.chat != nil && m.chat.picker != nil {
		var cmd tea.Cmd
		p := m.chat.picker
		before := p.in.Value()
		p.in, cmd = p.in.Update(msg)
		if p.in.Value() != before { // a paste; a cursor blink must not reset the choice
			p.filter()
		}
		return m, cmd
	}
	if m.chat != nil && m.chat.search != nil {
		var cmd tea.Cmd
		*m.chat.search, cmd = m.chat.search.Update(msg)
		return m, cmd
	}
	if m.focus == focusComposer && m.chat != nil {
		var cmd tea.Cmd
		m.chat.ta, cmd = m.chat.ta.Update(msg)
		return m, cmd
	}
	return m, nil
}

func errText(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.help {
		switch k {
		case "esc", "?", "f1", "q", "enter":
			m.help = false
		}
		return nil
	}
	if m.switcher != nil {
		return m.keySwitcher(msg, k)
	}
	switch k {
	case "f1":
		m.help = true
		return nil
	case "ctrl+l":
		// The terminal can lose pictures (tmux drops them while it redraws,
		// a new terminal attaches): send them again under a new name.
		m.imgGen++
		m.setStatus("Pictures sent again", false)
		return nil
	case "ctrl+j":
		m.switcher = newSwitcher(m)
		return nil
	}
	if m.chat != nil && m.chat.picker != nil {
		return m.keyPicker(msg, k)
	}
	if m.chat != nil && m.chat.react != nil {
		return m.keyReact(msg, k)
	}
	if k == "ctrl+o" && m.chat != nil && m.chat.search == nil && m.focus != focusSidebar {
		return m.openPicker()
	}
	if k == "ctrl+v" && m.canAttach() {
		return m.attachPasted("", m.focus == focusComposer)
	}
	if m.chat != nil && m.chat.search != nil {
		return m.keySearch(msg, k)
	}
	switch m.focus {
	case focusSidebar:
		return m.keySidebar(k)
	case focusMessages:
		return m.keyMessages(k)
	case focusComposer:
		return m.keyComposer(msg, k)
	case focusProject:
		return m.keyProject(k)
	}
	return nil
}

// common handles keys shared by every zone except the composer.
func (m *Model) common(k string) (tea.Cmd, bool) {
	switch k {
	case "?":
		m.help = true
	case "/":
		if m.chat == nil {
			m.switcher = newSwitcher(m) // nothing to search yet: jump instead
			return nil, true
		}
		return m.startSearch(), true
	case "q":
		return tea.Quit, true
	case "r":
		if !m.loading {
			m.loading = true
			m.setStatus("Refreshing…", false)
			return m.refresh(), true
		}
	default:
		return nil, false
	}
	return nil, true
}

func (m *Model) keySwitcher(msg tea.KeyPressMsg, k string) tea.Cmd {
	s := m.switcher
	switch k {
	case "esc":
		m.switcher = nil
	case "up":
		if s.cursor > 0 {
			s.cursor--
		}
	case "down":
		if s.cursor < len(s.found)-1 {
			s.cursor++
		}
	case "enter":
		m.switcher = nil
		if s.cursor < len(s.found) {
			return m.openItem(s.found[s.cursor])
		}
	default:
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		s.cursor = 0
		s.filter()
		return cmd
	}
	return nil
}

// startSearch opens the search bar for the open conversation.
func (m *Model) startSearch() tea.Cmd {
	c := m.chat
	cmd := m.setFocus(focusMessages)
	c.search = newSearchInput(m.th)
	c.searchFrom = c.sel
	c.matches = nil
	return tea.Batch(cmd, c.search.Focus())
}

func (m *Model) keySearch(msg tea.KeyPressMsg, k string) tea.Cmd {
	c := m.chat
	switch k {
	case "esc":
		c.search, c.matches = nil, nil
		c.sel, c.inner = min(c.searchFrom, len(c.lines)-1), 0
	case "enter":
		c.search, c.matches = nil, nil // stay on the match, back to browsing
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

func (m *Model) keySidebar(k string) tea.Cmd {
	if cmd, ok := m.common(k); ok {
		return cmd
	}
	s := &m.side
	switch k {
	case "up", "k":
		s.move(-1)
	case "down", "j":
		s.move(1)
	case "pgup":
		s.move(-10)
	case "pgdown":
		s.move(10)
	case "home":
		s.move(-len(s.items))
	case "end":
		s.move(len(s.items))
	case "tab":
		s.jumpSection(1)
	case "shift+tab":
		s.jumpSection(-1)
	case "enter", "right", "l":
		it, ok := s.selected()
		if !ok {
			return nil
		}
		if it.key() == m.openKey() {
			if m.proj != nil {
				return m.setFocus(focusProject)
			}
			return m.setFocus(focusComposer)
		}
		return m.openItem(it)
	}
	return nil
}

func (m *Model) loadOlder() tea.Cmd {
	c := m.chat
	if !c.more || c.older || !c.loaded {
		return nil
	}
	c.older = true
	return m.fetchLines(c.room, c.page+1)
}

func (m *Model) keyMessages(k string) tea.Cmd {
	if cmd, ok := m.common(k); ok {
		return cmd
	}
	c := m.chat
	n := len(c.lines)
	switch k {
	case "up", "k":
		switch {
		case c.inner > 0:
			c.inner = max(0, c.inner-innerStep)
		case c.sel > 0:
			c.sel--
			c.inner = c.overflow(c.sel) // arrive at the end of a tall message
		default:
			return m.loadOlder()
		}
	case "down", "j":
		switch {
		case c.inner < c.overflow(c.sel):
			c.inner += innerStep
		case c.sel >= n-1:
			return m.setFocus(focusComposer)
		default:
			c.sel++
			c.inner = 0
		}
	case "pgup":
		if c.inner > 0 {
			c.inner = max(0, c.inner-4*innerStep)
		} else if c.sel <= 0 {
			return m.loadOlder()
		} else {
			c.sel, c.inner = max(0, c.sel-8), 0
		}
	case "pgdown":
		if c.inner < c.overflow(c.sel) {
			c.inner += 4 * innerStep
		} else {
			c.sel, c.inner = min(n-1, c.sel+8), 0
		}
	case "home":
		c.sel, c.inner = 0, 0
		return m.loadOlder()
	case "end":
		c.sel = n - 1
		c.inner = c.overflow(c.sel)
	case "left", "h", "esc":
		return m.setFocus(focusSidebar)
	case "right", "enter", "i", "l":
		return m.setFocus(focusComposer)
	case "e":
		return m.startEdit()
	case "b":
		return m.startReact()
	case "d":
		l, ok := c.selectedLine()
		if !ok {
			return nil
		}
		var atts []bc.Attachment
		for _, a := range l.Attachments {
			if a.URL != "" {
				atts = append(atts, a)
			}
		}
		if len(atts) == 0 {
			m.setStatus("No file on this message to download", true)
			return nil
		}
		m.setStatus("Downloading…", false)
		return m.save(atts, m.DownloadDir)
	case "o", "y":
		if l, ok := c.selectedLine(); ok && l.AppURL != "" {
			if k == "y" {
				m.setStatus("Link copied", false)
				return tea.SetClipboard(l.AppURL)
			}
			m.setStatus("Opening in browser (link copied)", false)
			return openURL(l.AppURL)
		}
	}
	return nil
}

func (m *Model) keyComposer(msg tea.KeyPressMsg, k string) tea.Cmd {
	c := m.chat
	switch k {
	case "enter":
		text := strings.TrimSpace(c.ta.Value())
		if c.editing != 0 {
			if text == "" {
				m.setStatus("An edited message cannot be empty (esc cancels)", true)
				return nil
			}
			id := c.editing
			m.endEdit()
			m.setStatus("Saving…", false)
			return m.edit(c.room, id, text)
		}
		var cmds []tea.Cmd
		for _, f := range c.staged {
			id := m.nextTemp
			m.nextTemp--
			c.lines = append(c.lines, bc.Line{ID: id, Author: m.me, At: time.Now(), Content: "▤ " + filepath.Base(f) + " (uploading…)"})
			cmds = append(cmds, m.upload(c.room, f, id))
		}
		c.staged = nil
		if text != "" {
			c.ta.Reset()
			id := m.nextTemp
			m.nextTemp--
			c.lines = append(c.lines, bc.Line{ID: id, Author: m.me, At: time.Now(), Content: text})
			cmds = append(cmds, m.post(c.room, text, id))
		}
		return tea.Batch(cmds...)
	case "tab":
		if rest := c.completion(m.me); rest != "" {
			c.ta.InsertString(rest + " ")
		}
		return nil
	case "alt+enter", "shift+enter":
		c.ta.InsertString("\n")
		return nil
	case "esc":
		switch {
		case c.editing != 0:
			m.endEdit()
			m.setStatus("Edit cancelled", false)
			return nil
		case len(c.staged) > 0:
			dropPasted(c.staged[len(c.staged)-1])
			c.staged = c.staged[:len(c.staged)-1]
			return nil
		}
		return m.setFocus(focusSidebar)
	case "left":
		if c.ta.Value() == "" {
			return m.setFocus(focusSidebar)
		}
	case "up":
		if c.ta.Line() == 0 && len(c.lines) > 0 {
			return m.setFocus(focusMessages)
		}
	case "pgup":
		if len(c.lines) > 0 {
			cmd := m.setFocus(focusMessages)
			c.sel = max(0, c.sel-8)
			return cmd
		}
	}
	var cmd tea.Cmd
	c.ta, cmd = c.ta.Update(msg)
	return cmd
}

func (m *Model) keyProject(k string) tea.Cmd {
	if cmd, ok := m.common(k); ok {
		return cmd
	}
	p := m.proj
	switch k {
	case "left", "h":
		if p.move(-1, 0) {
			return m.setFocus(focusSidebar)
		}
	case "right", "l":
		p.move(1, 0)
	case "up", "k":
		p.move(0, -1)
	case "down", "j":
		p.move(0, 1)
	case "esc":
		return m.setFocus(focusSidebar)
	case "enter", "o":
		t, ok := p.selected()
		if !ok {
			return nil
		}
		if t.Name == "chat" {
			for _, r := range m.campfires {
				if r.ID == t.ID {
					return m.openRoom(r)
				}
			}
		}
		if t.AppURL == "" {
			m.setStatus(t.Title+" has no link to open", true)
			return nil
		}
		m.setStatus(t.Title+": opening in browser (link copied)", false)
		return openURL(t.AppURL)
	}
	return nil
}

// ---- view ----

func (m *Model) footer() string {
	th := m.th
	type hint struct{ k, d string }
	var hs []hint
	switch {
	case m.help:
		hs = []hint{{"esc", "close"}}
	case m.switcher != nil:
		hs = []hint{{"↑↓", "choose"}, {"enter", "open"}, {"esc", "close"}}
	case m.chat != nil && m.chat.search != nil:
		hs = []hint{{"↑↓", "previous / next match"}, {"enter", "stay here"}, {"esc", "cancel"}}
	case m.focus == focusSidebar:
		hs = []hint{{"↑↓", "move"}, {"enter", "open"}, {"tab", "next section"}, {"ctrl+j", "jump"}, {"?", "help"}, {"q", "quit"}}
	case m.chat != nil && m.chat.picker != nil:
		hs = []hint{{"↑↓", "choose"}, {"tab", "complete"}, {"enter", "attach"}, {"esc", "cancel"}}
	case m.chat != nil && m.chat.react != nil:
		hs = []hint{{"←→", "choose"}, {"enter", "react"}, {"esc", "cancel"}}
	case m.focus == focusMessages:
		hs = []hint{{"↑↓", "select"}, {"/", "search"}}
		if l, ok := m.chat.selectedLine(); ok && l.ID > 0 && m.chat.canWrite {
			hs = append(hs, hint{"b", "react"})
		}
		if l, ok := m.chat.selectedLine(); ok && l.ID > 0 && l.Author.ID == m.me.ID && strings.TrimSpace(l.Content) != "" {
			hs = append(hs, hint{"e", "edit"})
		}
		if l, ok := m.chat.selectedLine(); ok && len(l.Attachments) > 0 {
			hs = append(hs, hint{"d", "download"})
		}
		hs = append(hs, hint{"o", "open"}, hint{"y", "copy link"}, hint{"→", "write"}, hint{"←", "sidebar"}, hint{"?", "help"})
	case m.focus == focusComposer && m.chat != nil && m.chat.editing != 0:
		hs = []hint{{"enter", "save"}, {"alt+enter", "new line"}, {"esc", "cancel edit"}, {"F1", "help"}}
	case m.focus == focusComposer:
		hs = []hint{{"enter", "send"}, {"alt+enter", "new line"}, {"ctrl+o", "attach"}, {"↑", "messages"}, {"esc", "sidebar"}, {"ctrl+j", "jump"}, {"F1", "help"}}
	case m.focus == focusProject:
		hs = []hint{{"←→↑↓", "choose"}, {"enter", "open"}, {"esc", "sidebar"}, {"ctrl+j", "jump"}, {"?", "help"}}
	}
	var parts []string
	for _, h := range hs {
		parts = append(parts, th.accent().Render(h.k)+" "+th.dim().Render(h.d))
	}
	left := " " + strings.Join(parts, th.faint().Render("  ·  "))
	right := ""
	switch {
	case m.status != "" && time.Since(m.statusAt) < 6*time.Second:
		st := th.fg(th.Good)
		if m.statusErr {
			st = th.fg(th.Error)
		}
		right = st.Render(m.status)
	case m.me.Name != "":
		right = th.dim().Render(m.me.Name + " · " + time.Now().Format("15:04"))
	}
	rw := ansi.StringWidth(right)
	if rw > m.w/2 {
		right = ansi.Truncate(right, m.w/2, "…")
		rw = ansi.StringWidth(right)
	}
	return fit(left, m.w-rw-1) + right + " "
}

func (m *Model) welcome(w, h int) []string {
	th := m.th
	art := []string{
		th.accent().Render("        ▲"),
		th.accent().Render("       ▲ ▲"),
		th.accent().Render("      ▲ ") + th.fg(th.Accent2).Render("✦") + th.accent().Render(" ▲"),
		th.accent().Render("     ▔▔▔▔▔▔▔"),
		"",
		th.text().Bold(true).Render("basecamper"),
		th.dim().Render("Campfires and Pings, from the terminal"),
		"",
		th.dim().Render("Pick a conversation on the left and press ") + th.accent().Render("enter"),
		th.dim().Render("or press ") + th.accent().Render("ctrl+j") + th.dim().Render(" to jump anywhere, ") + th.accent().Render("?") + th.dim().Render(" for all keys"),
	}
	block := lipgloss.JoinVertical(lipgloss.Center, art...)
	return strings.Split(lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, block), "\n")
}

func (m *Model) mainPanel(w, h int) string {
	m.imgs = nil
	iw, ih := w-2, h-2
	mainFocus := m.focus != focusSidebar
	switch {
	case m.chat != nil:
		c := m.chat
		title := "◉ " + roomLabel(c.room)
		if c.room.Kind == bc.Ping {
			title = "✉ " + c.room.Title
		}
		comp := c.composer(m, iw, m.focus == focusComposer)
		lines := c.messages(m, iw, ih-len(comp), m.focus == focusMessages)
		m.imgs = m.viewImages(c, m.mainX+1, 1, iw, ih-len(comp))
		return m.th.panel(title, append(lines, comp...), w, h, mainFocus)
	case m.proj != nil:
		return m.th.panel("▦ "+m.proj.project.Name, m.proj.view(m, iw, ih, m.focus == focusProject), w, h, mainFocus)
	}
	return m.th.panel("", m.welcome(iw, ih), w, h, false)
}

func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.WindowTitle = "basecamper"
	if n := m.unreadCount(); n > 0 {
		v.WindowTitle = fmt.Sprintf("🟡 basecamper (%d)", n)
	}
	if m.w < 20 || m.h < 6 {
		v.Content = "basecamper needs a bigger window"
		return v
	}
	ph := m.h - 1
	var body string
	if m.w < narrowBelow {
		m.mainX, m.imgs = 0, nil
		if m.focus == focusSidebar {
			body = m.th.panel("basecamper", m.side.view(m, m.w-2, ph-2, true), m.w, ph, true)
		} else {
			body = m.mainPanel(m.w, ph)
		}
	} else {
		sw := min(38, max(26, m.w/4))
		m.mainX = sw
		side := m.th.panel("basecamper", m.side.view(m, sw-2, ph-2, m.focus == focusSidebar), sw, ph, m.focus == focusSidebar)
		body = lipgloss.JoinHorizontal(lipgloss.Top, side, m.mainPanel(m.w-sw, ph))
	}
	screen := body + "\n" + m.footer()
	if m.switcher != nil {
		screen = overlay(screen, m.switcher.view(m.th), m.w, m.h)
	} else if m.help {
		screen = overlay(screen, helpBox(m.th, m.pictureNote()), m.w, m.h)
	} else {
		v.Images = m.imgs // pictures would cover an overlay
	}
	v.Content = screen
	return v
}

// pictureNote says how pictures are drawn, for the help box.
func (m *Model) pictureNote() string {
	switch {
	case !m.Images:
		return "pictures: off (no_images)"
	case m.imgProto == "":
		return "pictures: checking the terminal…"
	}
	return "pictures: " + strings.ToLower(m.imgProto)
}

// startEdit puts the selected message, when it is yours, into the composer.
func (m *Model) startEdit() tea.Cmd {
	c := m.chat
	l, ok := c.selectedLine()
	switch {
	case !ok || l.ID <= 0:
		return nil
	case !c.canWrite:
		m.setStatus("Read-only here", true)
		return nil
	case l.Author.ID != m.me.ID:
		m.setStatus("You can only edit your own messages", true)
		return nil
	case strings.TrimSpace(l.Content) == "":
		m.setStatus("A file has no text to edit", true)
		return nil
	}
	if c.editing == 0 {
		c.draft = c.ta.Value()
	}
	c.editing = l.ID
	c.ta.SetValue(render.Source(l.Content))
	c.ta.MoveToEnd()
	c.ta.CursorEnd()
	return m.setFocus(focusComposer)
}

// endEdit leaves edit mode and brings back what was being written before.
func (m *Model) endEdit() {
	c := m.chat
	c.editing = 0
	c.ta.SetValue(c.draft)
	c.ta.MoveToEnd()
	c.ta.CursorEnd()
	c.draft = ""
}

package ui

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/bc"
)

// drive runs cmd and every command it leads to, feeding the results back in.
// Ticks and cursor blinks are skipped so the loop ends.
func drive(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 200; steps++ {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- c() }()
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-time.After(200 * time.Millisecond):
			continue // a timer (tick, blink): ignore
		}
		switch v := msg.(type) {
		case tea.BatchMsg:
			queue = append(queue, v...)
		case sidebarMsg, linesMsg, postedMsg, imageMsg:
			_, next := m.Update(v)
			queue = append(queue, next)
		}
	}
}

func press(t *testing.T, m *Model, keys ...string) {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "up":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "left":
			msg = tea.KeyPressMsg{Code: tea.KeyLeft}
		case "right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "ctrl+j":
			msg = tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}
		default:
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		_, cmd := m.Update(msg)
		drive(t, m, cmd)
	}
}

func typeText(t *testing.T, m *Model, s string) {
	t.Helper()
	for _, r := range s {
		press(t, m, string(r))
	}
}

func screen(m *Model) string { return ansi.Strip(m.View().Content) }

func fixture() (*bc.Fake, *Model) {
	now := time.Now()
	me := bc.Person{ID: 1, Name: "CH"}
	pia := bc.Person{ID: 2, Name: "Pia"}
	var lines []bc.Line
	for i := 1; i <= 40; i++ {
		lines = append(lines, bc.Line{ID: int64(i), Author: pia, At: now.Add(time.Duration(i-100) * time.Hour), Content: fmt.Sprintf("<p>line number %d</p>", i), Rich: true})
	}
	test := bc.Room{Kind: bc.Campfire, ID: 10, BucketID: 100, Title: "Campfire", Project: "Test project", UpdatedAt: now}
	other := bc.Room{Kind: bc.Campfire, ID: 20, BucketID: 200, Title: "Campfire", Project: "Other project", UpdatedAt: now.Add(-time.Hour)}
	ping := bc.Room{Kind: bc.Ping, ID: 30, BucketID: 300, Title: "Pia", UpdatedAt: now.Add(-2 * time.Hour)}
	f := &bc.Fake{
		MeP:    me,
		Fires:  []bc.Room{test, other},
		PingsL: []bc.Room{ping},
		ProjectsL: []bc.Project{
			{ID: 100, Name: "Test project", Tools: []bc.Tool{{ID: 10, Name: "chat", Title: "Campfire"}, {ID: 11, Name: "todoset", Title: "To-dos", AppURL: "https://example.com/t"}}},
			{ID: 200, Name: "Other project"},
		},
		RoomLines: map[int64][]bc.Line{10: lines, 20: {{ID: 900, Author: pia, At: now, Content: "hello other", Rich: true}}, 30: {{ID: 901, Author: pia, At: now, Content: "hello ping", Rich: true}}},
	}
	allow := []int64{100}
	m := New(bc.Guard(f, allow), allow, "ember")
	return f, m
}

func start(t *testing.T) (*bc.Fake, *Model) {
	t.Helper()
	f, m := fixture()
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	drive(t, m, m.refresh())
	return f, m
}

func TestSidebarListsEverything(t *testing.T) {
	_, m := start(t)
	s := screen(m)
	for _, want := range []string{"PINGS", "Pia", "CAMPFIRES", "Test project", "Other project", "PROJECTS", "? help"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen missing %q\n%s", want, s)
		}
	}
	for _, ln := range strings.Split(m.View().Content, "\n") {
		if w := ansi.StringWidth(ln); w > 110 {
			t.Fatalf("line wider than the window (%d): %q", w, ansi.Strip(ln))
		}
	}
}

func TestOpenRoomPostAndBrowse(t *testing.T) {
	f, m := start(t)
	press(t, m, "tab", "enter") // Pings -> Campfires, open the first (Test project)
	if m.chat == nil || m.chat.room.ID != 10 {
		t.Fatalf("expected Test project campfire open, got %+v", m.chat)
	}
	if m.focus != focusComposer {
		t.Fatalf("focus = %v, want composer", m.focus)
	}
	if s := screen(m); !strings.Contains(s, "line number 40") || !m.chat.more {
		t.Errorf("newest page not shown:\n%s", s)
	}

	typeText(t, m, "hi there")
	press(t, m, "enter")
	if len(f.Posted) != 1 || f.Posted[0] != "10:hi there" {
		t.Fatalf("posted = %v", f.Posted)
	}
	if s := screen(m); !strings.Contains(s, "hi there") || strings.Contains(s, "sending…") {
		t.Errorf("sent line not shown as delivered:\n%s", s)
	}
	for _, l := range m.chat.lines {
		if l.ID < 0 {
			t.Errorf("pending line left behind: %+v", l)
		}
	}

	// Arrow up from the composer browses messages; going past the top loads older ones.
	press(t, m, "up")
	if m.focus != focusMessages {
		t.Fatalf("up from composer: focus = %v, want messages", m.focus)
	}
	before := len(m.chat.lines)
	for i := 0; i < before+1; i++ {
		press(t, m, "up")
	}
	if len(m.chat.lines) <= before {
		t.Errorf("older page not loaded: %d lines before and after", before)
	}
	press(t, m, "left")
	if m.focus != focusSidebar {
		t.Errorf("left from messages: focus = %v, want sidebar", m.focus)
	}
}

func TestReadOnlyRoomsCannotPost(t *testing.T) {
	f, m := start(t)
	press(t, m, "enter") // the ping
	if m.chat == nil || m.chat.room.Kind != bc.Ping {
		t.Fatalf("expected the ping open, got %+v", m.chat)
	}
	if m.focus == focusComposer {
		t.Errorf("composer focused in a read-only room")
	}
	if s := screen(m); !strings.Contains(s, "Read-only here") || !strings.Contains(s, "hello ping") {
		t.Errorf("read-only notice or messages missing:\n%s", s)
	}
	typeText(t, m, "nope")
	press(t, m, "enter")
	if len(f.Posted) != 0 {
		t.Errorf("post reached the client from a read-only room: %v", f.Posted)
	}
}

func TestFailedPostGivesTextBack(t *testing.T) {
	f, m := start(t)
	f.PostErr = errors.New("boom")
	press(t, m, "tab", "enter")
	typeText(t, m, "keep me")
	press(t, m, "enter")
	if got := m.chat.ta.Value(); got != "keep me" {
		t.Errorf("composer = %q, want the unsent text back", got)
	}
	if !strings.Contains(screen(m), "Not sent") {
		t.Errorf("no error shown:\n%s", screen(m))
	}
}

func TestSwitcherHelpAndProjectPage(t *testing.T) {
	_, m := start(t)
	press(t, m, "?")
	if !strings.Contains(screen(m), "EVERYWHERE") {
		t.Fatalf("help not shown")
	}
	press(t, m, "esc", "ctrl+j")
	typeText(t, m, "test")
	if m.switcher == nil || len(m.switcher.found) != 2 {
		t.Fatalf("switcher results = %+v", m.switcher)
	}
	press(t, m, "down", "enter") // second hit: the project
	if m.proj == nil || m.proj.project.ID != 100 || m.focus != focusProject {
		t.Fatalf("project page not open: proj=%+v focus=%v", m.proj, m.focus)
	}
	if s := screen(m); !strings.Contains(s, "To-dos") || !strings.Contains(s, "Campfire") {
		t.Errorf("tools missing:\n%s", s)
	}
	press(t, m, "enter") // Campfire card opens the room in-app
	if m.chat == nil || m.chat.room.ID != 10 {
		t.Errorf("Campfire tool did not open the room")
	}
}

func TestSidebarArrowsStayInSection(t *testing.T) {
	_, m := start(t)
	for i := 0; i < 10; i++ {
		press(t, m, "down")
	}
	if it, _ := m.side.selected(); it.kind != itemRoom || it.room.Kind != bc.Ping {
		t.Fatalf("arrow keys left the Pings section: %+v", it)
	}
	press(t, m, "tab")
	if it, _ := m.side.selected(); it.room.Kind != bc.Campfire || it.kind != itemRoom {
		t.Fatalf("tab did not move to Campfires: %+v", it)
	}
}

func TestSearchConversation(t *testing.T) {
	_, m := start(t)
	press(t, m, "tab", "enter", "up", "/")
	if m.chat.search == nil {
		t.Fatal("search bar not open")
	}
	typeText(t, m, "number 3")
	if n := len(m.chat.matches); n != 10 { // 30..39 of the loaded page 26..40
		t.Fatalf("matches = %d, want 10", n)
	}
	if l, _ := m.chat.selectedLine(); l.ID != 39 {
		t.Errorf("selected line %d, want the newest match 39", l.ID)
	}
	press(t, m, "up")
	if l, _ := m.chat.selectedLine(); l.ID != 38 {
		t.Errorf("after up: line %d, want 38", l.ID)
	}
	press(t, m, "enter")
	if m.chat.search != nil || m.focus != focusMessages {
		t.Errorf("enter should close the bar and keep browsing")
	}
	if l, _ := m.chat.selectedLine(); l.ID != 38 {
		t.Errorf("selection lost after closing search")
	}
}

func TestImageThumbnailPlaced(t *testing.T) {
	f, m := fixture()
	m.Images = true
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	f.Files = map[string][]byte{"https://x/pic.png": buf.Bytes()}
	f.RoomLines[10] = append(f.RoomLines[10], bc.Line{
		ID: 500, Author: bc.Person{ID: 2, Name: "Pia"}, At: time.Now(),
		Attachments: []bc.Attachment{{Name: "pic.png", ContentType: "image/png", Size: 1234, URL: "https://x/pic.png"}},
	})
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	drive(t, m, m.refresh())
	press(t, m, "tab", "enter")

	th := m.thumbs["https://x/pic.png"]
	if th == nil || th.img == nil {
		t.Fatalf("thumbnail not loaded: %+v", th)
	}
	if b := th.img.Bounds(); b.Dx() > thumbMaxW || b.Dy() > thumbMaxH {
		t.Errorf("thumbnail not scaled down: %v", b)
	}
	v := m.View()
	if len(v.Images) != 1 {
		t.Fatalf("view has %d images, want 1", len(v.Images))
	}
	im := v.Images[0]
	lines := strings.Split(ansi.Strip(v.Content), "\n")
	if im.Y < 2 || !strings.Contains(lines[im.Y-1], "pic.png") {
		t.Errorf("image at row %d is not right under its file name; row above: %q", im.Y, lines[im.Y-1])
	}
	if im.Height != thumbRows || im.X <= m.mainX {
		t.Errorf("unexpected box: %+v", im)
	}
	press(t, m, "esc", "?")
	if n := len(m.View().Images); n != 0 {
		t.Errorf("images drawn over the help overlay: %d", n)
	}
}

func TestWindowTitleShowsUnread(t *testing.T) {
	f, m := start(t)
	if got := m.View().WindowTitle; got != "basecamper" {
		t.Fatalf("title = %q with nothing unread", got)
	}
	f.Fires[1].UpdatedAt = time.Now().Add(time.Minute) // new activity in Other project
	drive(t, m, m.refresh())
	if got := m.View().WindowTitle; got != "🟡 basecamper (1)" {
		t.Errorf("title = %q, want the unread marker", got)
	}
	press(t, m, "tab", "enter") // unread rooms sort first: this opens it
	if got := m.View().WindowTitle; got != "basecamper" {
		t.Errorf("title = %q after reading", got)
	}
}

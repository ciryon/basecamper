package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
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
		case sidebarMsg, linesMsg, postedMsg, imageMsg, readMsg, editedMsg, savedMsg, boostsMsg, boostedMsg, clipMsg:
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
		case "ctrl+o":
			msg = tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		case "ctrl+v":
			msg = tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}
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
	other := bc.Room{Kind: bc.Campfire, ID: 20, BucketID: 200, Title: "Campfire", Project: "Other project", UpdatedAt: now.Add(-time.Second)}
	ping := bc.Room{Kind: bc.Ping, ID: 30, BucketID: 300, Title: "Pia", UpdatedAt: now.Add(-2 * time.Second)}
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

func TestOpeningMarksReadOnBasecamp(t *testing.T) {
	f, m := fixture()
	other := f.Fires[1] // Other project
	f.UnreadMap = map[string]int{other.Key(): 3}
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	drive(t, m, m.refresh())
	if got := m.View().WindowTitle; got != "🟡 basecamper (1)" {
		t.Fatalf("title = %q, want one unread", got)
	}
	press(t, m, "tab", "enter") // unread sorts first
	if m.chat == nil || m.chat.room.ID != other.ID {
		t.Fatalf("expected Other project open, got %+v", m.chat)
	}
	if len(f.MarkedRead) != 1 || f.MarkedRead[0] != other.Key() {
		t.Fatalf("MarkedRead = %v, want the opened room", f.MarkedRead)
	}
	// A restart asks Basecamp again: it must not come back as unread.
	_, again := fixture()
	again.client = m.client
	again.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	drive(t, again, again.refresh())
	if got := again.View().WindowTitle; got != "basecamper" {
		t.Errorf("after restart title = %q, want nothing unread", got)
	}

	// New messages while the conversation is on screen are marked read too.
	f.UnreadMap = map[string]int{other.Key(): 1}
	drive(t, m, m.refresh())
	if len(f.MarkedRead) != 2 {
		t.Errorf("open conversation not re-marked: %v", f.MarkedRead)
	}
	// Rooms that were never opened stay unread on Basecamp.
	f.UnreadMap = map[string]int{f.PingsL[0].Key(): 1}
	drive(t, m, m.refresh())
	if len(f.MarkedRead) != 2 {
		t.Errorf("a room that is not open was marked read: %v", f.MarkedRead)
	}
}

func TestQuietRoomsFoldAway(t *testing.T) {
	f, m := fixture()
	old := time.Now().Add(-48 * time.Hour)
	f.PingsL = append(f.PingsL, bc.Room{Kind: bc.Ping, ID: 31, BucketID: 301, Title: "Old ping", UpdatedAt: old})
	f.Fires = append(f.Fires, bc.Room{Kind: bc.Campfire, ID: 21, BucketID: 201, Title: "Campfire", Project: "Old fire", UpdatedAt: old})
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	drive(t, m, m.refresh())
	s := screen(m)
	if strings.Contains(s, "Old ping") || strings.Contains(s, "Old fire") {
		t.Fatalf("rooms quiet today are listed:\n%s", s)
	}
	if n := strings.Count(s, "1 quiet today"); n != 2 {
		t.Fatalf("want a fold row under Pings and Campfires, got %d:\n%s", n, s)
	}
	press(t, m, "down", "enter") // Pings: Pia, then the fold row
	if s := screen(m); !strings.Contains(s, "Old ping") || !strings.Contains(s, "show fewer") {
		t.Errorf("fold row did not expand Pings:\n%s", s)
	}
}

// openTest opens the writable test campfire and adds a line of mine to it.
func openTest(t *testing.T, f *bc.Fake, m *Model, mine string) {
	t.Helper()
	f.RoomLines[10] = append(f.RoomLines[10], bc.Line{ID: 500, Author: f.MeP, At: time.Now(), Content: mine, Rich: true})
	_, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	drive(t, m, cmd)
	drive(t, m, m.Init())
	for _, r := range m.campfires {
		if r.ID == 10 {
			drive(t, m, m.openRoom(r))
		}
	}
	if m.chat == nil || m.focus != focusComposer {
		t.Fatalf("test campfire not open")
	}
}

func TestEditOwnMessage(t *testing.T) {
	f, m := fixture()
	openTest(t, f, m, `teh <a href="https://example.com/x">https://example.com/x</a> thing`)
	typeText(t, m, "draft")
	press(t, m, "up") // messages, newest selected: mine
	if !strings.Contains(screen(m), "e edit") {
		t.Fatalf("no edit hint on my own message:\n%s", screen(m))
	}
	press(t, m, "e")
	if m.focus != focusComposer || m.chat.editing != 500 {
		t.Fatalf("not editing: focus=%v editing=%d", m.focus, m.chat.editing)
	}
	if got := m.chat.ta.Value(); got != "teh https://example.com/x thing" {
		t.Fatalf("composer has %q", got)
	}
	if !strings.Contains(screen(m), "editing your message") {
		t.Fatalf("no editing label:\n%s", screen(m))
	}
	// esc cancels and brings the draft back
	press(t, m, "esc")
	if m.chat.editing != 0 || m.chat.ta.Value() != "draft" || len(f.Edited) != 0 {
		t.Fatalf("cancel: editing=%d value=%q edited=%v", m.chat.editing, m.chat.ta.Value(), f.Edited)
	}
	press(t, m, "up", "e")
	m.chat.ta.SetValue("the https://example.com/x thing & more")
	press(t, m, "enter")
	want := `500:<div>the <a href="https://example.com/x">https://example.com/x</a> thing &amp; more</div>`
	if len(f.Edited) != 1 || f.Edited[0] != want {
		t.Fatalf("edited = %q, want %q", f.Edited, want)
	}
	if m.chat.editing != 0 || m.chat.ta.Value() != "draft" {
		t.Fatalf("after save: editing=%d value=%q", m.chat.editing, m.chat.ta.Value())
	}
	if !strings.Contains(screen(m), "thing & more") || len(f.Posted) != 0 {
		t.Fatalf("edit not shown, or posted as new: %v\n%s", f.Posted, screen(m))
	}
}

func TestCannotEditOthersMessage(t *testing.T) {
	f, m := fixture()
	openTest(t, f, m, "mine")
	press(t, m, "up", "up", "e") // the line above mine is Pia's
	if m.chat.editing != 0 || m.focus != focusMessages {
		t.Fatalf("editing someone else's message")
	}
	if strings.Contains(screen(m), "e edit") {
		t.Fatalf("edit hint on someone else's message")
	}
}

func TestEditFailureKeepsText(t *testing.T) {
	f, m := fixture()
	openTest(t, f, m, "mine")
	f.EditErr = errors.New("boom")
	press(t, m, "up", "e")
	m.chat.ta.SetValue("changed")
	press(t, m, "enter")
	if m.chat.editing != 500 || m.chat.ta.Value() != "changed" {
		t.Fatalf("after failed save: editing=%d value=%q", m.chat.editing, m.chat.ta.Value())
	}
}

func TestDropFileUploads(t *testing.T) {
	f, m := fixture()
	openTest(t, f, m, "mine")
	dir := t.TempDir()
	path := filepath.Join(dir, "my notes.txt")
	if err := os.WriteFile(path, []byte("hello file"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The terminal pastes the dropped path, escaped.
	_, cmd := m.Update(tea.PasteMsg{Content: strings.ReplaceAll(path, " ", `\ `)})
	drive(t, m, cmd)
	if len(m.chat.staged) != 1 || !strings.Contains(screen(m), "my notes.txt") {
		t.Fatalf("not staged: %v\n%s", m.chat.staged, screen(m))
	}
	if len(f.Uploaded) != 0 {
		t.Fatalf("uploaded before enter")
	}
	typeText(t, m, "see this")
	press(t, m, "enter")
	if len(f.Uploaded) != 1 || f.Uploaded[0] != "10:my notes.txt:text/plain:10" {
		t.Fatalf("uploaded = %q", f.Uploaded)
	}
	if len(f.Posted) != 1 || f.Posted[0] != "10:see this" || len(m.chat.staged) != 0 {
		t.Fatalf("posted=%q staged=%v", f.Posted, m.chat.staged)
	}
	// Pasted text that is not a file is just text.
	_, cmd = m.Update(tea.PasteMsg{Content: "/no/such/file here"})
	drive(t, m, cmd)
	if len(m.chat.staged) != 0 || m.chat.ta.Value() != "/no/such/file here" {
		t.Fatalf("plain paste: staged=%v value=%q", m.chat.staged, m.chat.ta.Value())
	}
}

func TestEscRemovesStagedFile(t *testing.T) {
	f, m := fixture()
	openTest(t, f, m, "mine")
	path := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(path, []byte("x"), 0o644)
	m.chat.stage(path)
	press(t, m, "esc")
	if len(m.chat.staged) != 0 || m.focus != focusComposer {
		t.Fatalf("staged=%v focus=%v", m.chat.staged, m.focus)
	}
}

func TestPickFileWithKeyboard(t *testing.T) {
	f, m := fixture()
	openTest(t, f, m, "mine")
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "pic.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "zeta.txt"), []byte("z"), 0o644)
	m.lastDir = dir
	press(t, m, "ctrl+o")
	if m.chat.picker == nil || !strings.Contains(screen(m), "attach a file") || !strings.Contains(screen(m), "sub/") {
		t.Fatalf("picker not shown:\n%s", screen(m))
	}
	press(t, m, "enter") // into sub/
	press(t, m, "enter") // pic.png
	if m.chat.picker != nil || len(m.chat.staged) != 1 || filepath.Base(m.chat.staged[0]) != "pic.png" {
		t.Fatalf("picker=%v staged=%v", m.chat.picker != nil, m.chat.staged)
	}
	press(t, m, "enter")
	if len(f.Uploaded) != 1 || f.Uploaded[0] != "10:pic.png:image/png:8" {
		t.Fatalf("uploaded = %q", f.Uploaded)
	}
	// esc closes the picker without attaching
	press(t, m, "ctrl+o", "esc")
	if m.chat.picker != nil || len(m.chat.staged) != 0 {
		t.Fatalf("esc left picker=%v staged=%v", m.chat.picker != nil, m.chat.staged)
	}
}

func TestDownloadAttachment(t *testing.T) {
	f, m := fixture()
	f.Files = map[string][]byte{"https://x/report.pdf": []byte("pdf bytes")}
	f.RoomLines[10] = append(f.RoomLines[10], bc.Line{ID: 600, Author: bc.Person{ID: 2, Name: "Pia"}, At: time.Now(), Rich: true,
		Attachments: []bc.Attachment{{Name: "report.pdf", ContentType: "application/pdf", Size: 9, URL: "https://x/report.pdf"}}})
	openTest(t, f, m, "mine")
	m.DownloadDir = t.TempDir()
	press(t, m, "up", "up") // mine, then the file above it
	if !strings.Contains(screen(m), "d download") {
		t.Fatalf("no download hint:\n%s", screen(m))
	}
	press(t, m, "d", "d")
	for _, name := range []string{"report.pdf", "report (2).pdf"} {
		b, err := os.ReadFile(filepath.Join(m.DownloadDir, name))
		if err != nil || string(b) != "pdf bytes" {
			t.Fatalf("%s: %q %v", name, b, err)
		}
	}
	if !strings.Contains(m.status, "Saved") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestAvatarNextToName(t *testing.T) {
	f, m := fixture()
	m.Images, m.Avatars = true, true
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 260, 200))); err != nil {
		t.Fatal(err)
	}
	f.Files = map[string][]byte{"https://x/pia.png": buf.Bytes()}
	pia := bc.Person{ID: 2, Name: "Pia", Avatar: "https://x/pia.png"}
	f.RoomLines[10] = append(f.RoomLines[10], bc.Line{ID: 500, Author: pia, At: time.Now(), Content: "with a face", Rich: true})
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	drive(t, m, m.refresh())
	press(t, m, "tab", "enter")

	// Half blocks cannot draw a face in two cells: no avatar, no gap.
	m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20})
	if v := m.View(); len(v.Images) != 0 {
		t.Fatalf("avatars drawn with half blocks: %d", len(v.Images))
	}

	m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	v := m.View()
	if len(v.Images) != 1 {
		t.Fatalf("view has %d images, want 1 avatar", len(v.Images))
	}
	im := v.Images[0]
	if im.Width != avatarCols || im.Height != 1 {
		t.Errorf("avatar is %dx%d cells", im.Width, im.Height)
	}
	if b := im.Image.Bounds(); b.Dx() != avatarPx || b.Dy() != avatarPx {
		t.Errorf("avatar picture is %v", b)
	}
	row := strings.Split(ansi.Strip(v.Content), "\n")[im.Y]
	cells := []rune(row)
	if at := strings.Index(string(cells[im.X:]), "Pia"); at != avatarCols+1 {
		t.Errorf("name not right after the avatar: %q", string(cells[im.X:im.X+12]))
	}
}

func TestPickFileUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, "Downloads"), 0o755)
	os.MkdirAll(filepath.Join(home, "Pictures"), 0o755)
	os.WriteFile(filepath.Join(home, "Pictures", "wall.png"), []byte("x"), 0o644)
	f, m := fixture()
	openTest(t, f, m, "mine")
	press(t, m, "ctrl+o") // starts in the home folder
	p := m.chat.picker
	if p == nil || p.in.Value() != "~/" || len(p.matches) != 2 || !strings.HasSuffix(p.matches[1], "/Pictures/") {
		t.Fatalf("home listing wrong: %q %v", p.in.Value(), p.matches)
	}
	press(t, m, "down")
	m.Update(struct{ blink int }{1}) // any other message, such as a cursor blink
	press(t, m, "enter")
	if p.in.Value() != "~/Pictures/" || len(p.matches) != 1 {
		t.Fatalf("inside Pictures: %q %v", p.in.Value(), p.matches)
	}
	press(t, m, "enter")
	if len(m.chat.staged) != 1 || m.chat.staged[0] != filepath.Join(home, "Pictures", "wall.png") {
		t.Fatalf("staged = %v", m.chat.staged)
	}
	// The next time starts where the last file came from.
	m.chat.staged = nil
	press(t, m, "ctrl+o")
	if got := m.chat.picker.in.Value(); got != "~/Pictures/" {
		t.Fatalf("second time starts at %q", got)
	}
}

func TestReactToMessage(t *testing.T) {
	f, m := fixture()
	pia := bc.Person{ID: 2, Name: "Pia"}
	f.BoostsBy = map[int64][]bc.Boost{40: {{ID: 7, Content: "🎉", By: pia}, {ID: 8, Content: "🎉", By: bc.Person{ID: 3, Name: "Tom"}}}}
	openTest(t, f, m, "mine")
	if !strings.Contains(screen(m), "🎉 2") {
		t.Fatalf("existing reactions not shown:\n%s", screen(m))
	}
	press(t, m, "up", "up") // mine, then Pia's line 40
	if !strings.Contains(screen(m), "b react") {
		t.Fatalf("no react hint:\n%s", screen(m))
	}
	press(t, m, "b")
	if m.chat.react == nil || !strings.Contains(screen(m), "react to Pia") {
		t.Fatalf("picker not shown:\n%s", screen(m))
	}
	press(t, m, "right", "enter") // second choice: 👏
	if got := f.BoostsBy[40]; len(got) != 3 || got[2].Content != "👏" || got[2].By.ID != 1 {
		t.Fatalf("boosts = %+v", got)
	}
	if m.chat.react != nil || !strings.Contains(screen(m), "👏") || m.focus != focusMessages {
		t.Fatalf("after reacting:\n%s", screen(m))
	}
	// The same choice again takes it back.
	press(t, m, "b", "right")
	if !strings.Contains(screen(m), "takes it back") {
		t.Fatalf("no take-back note:\n%s", screen(m))
	}
	press(t, m, "enter")
	if got := f.BoostsBy[40]; len(got) != 2 {
		t.Fatalf("not taken back: %+v", got)
	}
	// A typed reaction, and esc cancels.
	press(t, m, "b")
	typeText(t, m, "nice")
	press(t, m, "enter")
	if got := f.BoostsBy[40]; len(got) != 3 || got[2].Content != "nice" {
		t.Fatalf("typed reaction: %+v", got)
	}
	press(t, m, "b", "esc")
	if m.chat.react != nil || len(f.BoostsBy[40]) != 3 {
		t.Fatalf("esc did not cancel")
	}
}

func TestReadElsewhereClearsUnread(t *testing.T) {
	f, m := start(t)
	other := f.Fires[1]
	// A new message arrives while basecamper is open.
	f.Fires[1].UpdatedAt = time.Now().Add(time.Minute)
	f.UnreadMap = map[string]int{other.Key(): 1}
	drive(t, m, m.refresh())
	if got := m.View().WindowTitle; got != "🟡 basecamper (1)" {
		t.Fatalf("title = %q, want one unread", got)
	}
	// It is read on the phone: Basecamp stops listing it.
	f.UnreadMap = map[string]int{}
	drive(t, m, m.refresh())
	if got := m.View().WindowTitle; got != "basecamper" {
		t.Fatalf("title = %q after reading elsewhere", got)
	}
	// The next message lights it up again.
	f.Fires[1].UpdatedAt = time.Now().Add(2 * time.Minute)
	f.UnreadMap = map[string]int{other.Key(): 1}
	drive(t, m, m.refresh())
	if got := m.View().WindowTitle; got != "🟡 basecamper (1)" {
		t.Fatalf("title = %q, want unread again", got)
	}
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPastedPictureIsAttachedNotTyped(t *testing.T) {
	f, m := start(t)
	old := readClipboard
	defer func() { readClipboard = old }()
	pic := tinyPNG(t)
	readClipboard = func(context.Context) (clip, error) { return clip{data: pic, mime: "image/png"}, nil }
	press(t, m, "tab", "enter") // the writable campfire

	// The terminal pastes nothing for a picture: it comes from the clipboard.
	_, cmd := m.Update(tea.PasteMsg{Content: ""})
	drive(t, m, cmd)
	if len(m.chat.staged) != 1 || !strings.HasSuffix(m.chat.staged[0], ".png") {
		t.Fatalf("staged = %v", m.chat.staged)
	}
	path := m.chat.staged[0]
	if !strings.Contains(screen(m), "pasted-") || m.chat.ta.Value() != "" {
		t.Fatalf("chip missing or bytes typed:\n%s", screen(m))
	}
	press(t, m, "enter")
	if len(f.Uploaded) != 1 || !strings.Contains(f.Uploaded[0], ":pasted-") {
		t.Fatalf("Uploaded = %v", f.Uploaded)
	}
	if _, err := os.Stat(path); err == nil {
		t.Errorf("temporary file left behind: %s", path)
	}

	// The bytes themselves, pasted: attached when whole, never typed.
	_, cmd = m.Update(tea.PasteMsg{Content: string(pic)})
	drive(t, m, cmd)
	if len(m.chat.staged) != 1 || m.chat.ta.Value() != "" {
		t.Fatalf("staged = %v, composer = %q", m.chat.staged, m.chat.ta.Value())
	}
	press(t, m, "esc")
	if len(m.chat.staged) != 0 {
		t.Fatalf("esc kept the file")
	}

	// Bytes that are no picture, with nothing useful on the clipboard.
	readClipboard = func(context.Context) (clip, error) { return clip{text: "hello"}, nil }
	_, cmd = m.Update(tea.PasteMsg{Content: "\x7fELF\x02\x01\x01\x00\x00\x00\x00\x03\x00>\x00\x01"})
	drive(t, m, cmd)
	if m.chat.ta.Value() != "" || len(m.chat.staged) != 0 || !strings.Contains(screen(m), "Nothing attached") {
		t.Fatalf("binary paste: composer = %q\n%s", m.chat.ta.Value(), screen(m))
	}

	// ctrl+v with text on the clipboard types it; a stray escape is dropped.
	readClipboard = func(context.Context) (clip, error) { return clip{text: "he\x1bllo"}, nil }
	press(t, m, "ctrl+v")
	if got := m.chat.ta.Value(); got != "hello" {
		t.Fatalf("composer = %q", got)
	}
	// Ordinary pasted text still lands in the composer, cleaned.
	_, cmd = m.Update(tea.PasteMsg{Content: " w\x1borld\r\nbye"})
	drive(t, m, cmd)
	if got := m.chat.ta.Value(); got != "hello world\nbye" {
		t.Fatalf("composer = %q", got)
	}
}

func TestDeletedLinesDisappear(t *testing.T) {
	f, m := fixture()
	openTest(t, f, m, "mine")
	room := m.chat.room
	all := f.RoomLines[room.ID]
	if len(all) < 20 {
		t.Fatalf("fixture has %d lines, want two pages", len(all))
	}
	newest, mid := all[len(all)-2], all[len(all)-6] // the very last is seconds old, and protected
	if !strings.Contains(screen(m), "line number 40") {
		t.Fatalf("line 40 not on screen:\n%s", screen(m))
	}
	before := len(m.chat.lines)
	// Two lines are un-sent in Basecamp: a recent one and one further up.
	var left []bc.Line
	for _, l := range all {
		if l.ID != newest.ID && l.ID != mid.ID {
			left = append(left, l)
		}
	}
	f.RoomLines[room.ID] = left
	drive(t, m, m.fetchLines(room, 1))
	for _, l := range m.chat.lines {
		if l.ID == newest.ID || l.ID == mid.ID {
			t.Fatalf("deleted line %d still shown", l.ID)
		}
	}
	// Lines the page shifted in are added; nothing else is lost.
	if got := len(m.chat.lines); got < before-2 {
		t.Fatalf("lines = %d, was %d: lost more than the two deleted", got, before)
	}
}

func TestSearchStepsLikeVim(t *testing.T) {
	_, m := start(t)
	press(t, m, "tab", "enter", "up", "/")
	typeText(t, m, "number 3")
	press(t, m, "enter")
	sel := func() int64 { l, _ := m.chat.selectedLine(); return l.ID }
	if m.chat.search != nil || m.chat.query != "number 3" || sel() != 39 {
		t.Fatalf("after enter: bar %v, query %q, line %d", m.chat.search != nil, m.chat.query, sel())
	}
	if s := screen(m); !strings.Contains(s, "1 of 10") && !strings.Contains(s, "10 of 10") {
		t.Fatalf("no match count:\n%s", s)
	}
	press(t, m, "n", "n")
	if sel() != 37 {
		t.Fatalf("after n n: line %d, want 37", sel())
	}
	press(t, m, "N")
	if sel() != 38 {
		t.Fatalf("after N: line %d, want 38", sel())
	}
	// Moving about by hand, n carries on from where you are.
	press(t, m, "up", "up", "up", "up", "up") // line 33
	press(t, m, "n")
	if sel() != 32 {
		t.Fatalf("n from 33: line %d, want 32", sel())
	}
	press(t, m, "n", "n") // 31, 30: the oldest match loaded
	if sel() != 30 {
		t.Fatalf("line %d, want 30", sel())
	}
	press(t, m, "n") // fetches older pages until line 3 turns up
	if sel() != 3 {
		t.Fatalf("n past the loaded messages: line %d, want 3", sel())
	}
	press(t, m, "n") // nothing older anywhere: round to the newest
	if sel() != 39 {
		t.Fatalf("wrap: line %d, want 39", sel())
	}
	press(t, m, "esc")
	if m.chat.query != "" || m.focus != focusMessages || sel() != 39 {
		t.Fatalf("esc should only end the search")
	}
	press(t, m, "n") // no search: nothing happens
	if sel() != 39 {
		t.Fatalf("n without a search moved to %d", sel())
	}
}

func TestHighlight(t *testing.T) {
	th := themes["dusk"]
	got := highlight(th.dim().Render("Say Hello, hello"), "hello", th)
	if ansi.Strip(got) != "Say Hello, hello" {
		t.Fatalf("text changed: %q", ansi.Strip(got))
	}
	if strings.Count(got, "\x1b[") < 4 {
		t.Fatalf("matches not styled: %q", got)
	}
}

package ui

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ciryon/basecamper/internal/bc"
)

// maxUpload is the largest file basecamper will send; it is read into memory.
const maxUpload = 250 << 20

// droppedFiles reads text pasted into the composer as file paths, the way a
// terminal passes on a drag and drop: one or more paths, quoted, escaped or
// as file:// addresses. It returns nil unless every one is an existing file.
func droppedFiles(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 8192 {
		return nil
	}
	var tokens []string
	var cur strings.Builder
	quote := rune(0)
	has := false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, has = r, true
		case r == '\\' && i+1 < len(rs):
			i++
			cur.WriteRune(rs[i])
			has = true
		case r == ' ' || r == '\n' || r == '\r' || r == '\t':
			if has {
				tokens = append(tokens, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if quote != 0 {
		return nil
	}
	if has {
		tokens = append(tokens, cur.String())
	}
	var out []string
	for _, t := range tokens {
		if strings.HasPrefix(t, "file://") {
			u, err := url.Parse(t)
			if err != nil {
				return nil
			}
			t = u.Path
		}
		if !filepath.IsAbs(t) && !strings.HasPrefix(t, "~/") {
			return nil // typed text, not a dropped file
		}
		t = expandHome(t)
		if fi, err := os.Stat(t); err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		out = append(out, t)
	}
	return out
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return strings.TrimSuffix(home, "/") + p[1:] // keeps a trailing slash, which means "inside"
		}
	}
	return p
}

// tildePath shortens the home folder to ~ for display.
func tildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if p == home {
			return "~"
		}
		if strings.HasPrefix(p, home+"/") {
			return "~" + p[len(home):]
		}
	}
	return p
}

// stage adds files to send with the next enter.
func (c *chatView) stage(paths ...string) {
	for _, p := range paths {
		dup := false
		for _, s := range c.staged {
			dup = dup || s == p
		}
		if !dup {
			c.staged = append(c.staged, p)
		}
	}
}

func fileType(path string, head []byte) string {
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); t != "" {
		if i := strings.Index(t, ";"); i > 0 {
			t = t[:i]
		}
		return t
	}
	t := http.DetectContentType(head)
	if i := strings.Index(t, ";"); i > 0 {
		t = t[:i]
	}
	return t
}

// upload sends one file to the room; tempID is its placeholder line.
func (m *Model) upload(room bc.Room, path string, tempID int64) tea.Cmd {
	c := m.client
	return func() tea.Msg {
		fail := func(err error) tea.Msg {
			return postedMsg{key: room.Key(), tempID: tempID, file: path, err: err}
		}
		fi, err := os.Stat(path)
		if err != nil {
			return fail(err)
		}
		if fi.Size() > maxUpload {
			return fail(fmt.Errorf("%s is larger than %s", filepath.Base(path), humanSize(maxUpload)))
		}
		f, err := os.Open(path)
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		head := make([]byte, 512)
		n, _ := f.Read(head)
		if _, err := f.Seek(0, 0); err != nil {
			return fail(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		line, err := c.Upload(ctx, room, filepath.Base(path), fileType(path, head[:n]), f)
		return postedMsg{key: room.Key(), tempID: tempID, file: path, line: line, err: err}
	}
}

type editedMsg struct {
	key  string
	id   int64
	text string
	line bc.Line
	err  error
}

func (m *Model) edit(room bc.Room, id int64, text string) tea.Cmd {
	content := editHTML(text, m.chat.people(m.me))
	c := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		line, err := c.Edit(ctx, room, id, content)
		return editedMsg{key: room.Key(), id: id, text: text, line: line, err: err}
	}
}

// ---- choosing a file with the keyboard ----

// filePicker is a path being typed, with the files that match it.
type filePicker struct {
	in      textinput.Model
	matches []string // full paths; folders end in /
	cur     int
}

func newFilePicker(th Theme, start string) *filePicker {
	in := textinput.New()
	in.Prompt = "▤ "
	st := in.Styles()
	st.Focused.Prompt = th.accent().Bold(true)
	st.Focused.Text = th.text()
	in.SetStyles(st)
	in.SetValue(start)
	in.CursorEnd()
	p := &filePicker{in: in}
	p.filter()
	return p
}

// filter lists what the typed path could become.
func (p *filePicker) filter() {
	typed := p.in.Value()
	full := expandHome(typed)
	dir, base := filepath.Split(full)
	if typed == "" {
		dir, base = ".", ""
	} else if dir == "" {
		dir = "."
	}
	p.matches, p.cur = nil, 0
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	lower := strings.ToLower(base)
	var dirs, files []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(name), lower) {
			continue
		}
		path := filepath.Join(dir, name)
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(path); err == nil {
				isDir = fi.IsDir()
			}
		}
		if isDir {
			dirs = append(dirs, path+"/")
		} else {
			files = append(files, path)
		}
	}
	sort.Strings(dirs)
	sort.Strings(files)
	p.matches = append(dirs, files...)
}

func (p *filePicker) set(path string) {
	shown := tildePath(strings.TrimSuffix(path, "/"))
	if strings.HasSuffix(path, "/") {
		shown += "/"
	}
	p.in.SetValue(shown)
	p.in.CursorEnd()
	p.filter()
}

// keyPicker handles a key while a file is being chosen.
func (m *Model) keyPicker(msg tea.KeyPressMsg, k string) tea.Cmd {
	c := m.chat
	p := c.picker
	switch k {
	case "esc":
		c.picker = nil
	case "up":
		if p.cur > 0 {
			p.cur--
		}
	case "down":
		if p.cur < len(p.matches)-1 {
			p.cur++
		}
	case "tab", "right":
		if k == "right" && p.in.Position() < len([]rune(p.in.Value())) {
			break // moving the cursor inside the path
		}
		if p.cur < len(p.matches) {
			p.set(p.matches[p.cur])
		}
		return nil
	case "enter":
		pick := expandHome(p.in.Value())
		if fi, err := os.Stat(pick); err != nil || !fi.Mode().IsRegular() || strings.HasSuffix(p.in.Value(), "/") {
			if p.cur >= len(p.matches) {
				return nil
			}
			pick = p.matches[p.cur]
		}
		if strings.HasSuffix(pick, "/") {
			p.set(pick)
			return nil
		}
		c.stage(pick)
		m.lastDir = filepath.Dir(pick)
		c.picker = nil
		return nil
	default:
		var cmd tea.Cmd
		p.in, cmd = p.in.Update(msg)
		p.filter()
		return cmd
	}
	if k == "right" {
		var cmd tea.Cmd
		p.in, cmd = p.in.Update(msg)
		return cmd
	}
	return nil
}

// openPicker starts choosing a file to attach.
func (m *Model) openPicker() tea.Cmd {
	c := m.chat
	if c == nil || !c.canWrite {
		return nil
	}
	start := m.lastDir
	if start == "" {
		start, _ = os.UserHomeDir()
	}
	cmd := m.setFocus(focusComposer)
	c.picker = newFilePicker(m.th, tildePath(start)+"/")
	return tea.Batch(cmd, c.picker.in.Focus())
}

// pickerLines draws the path being typed and the files that match it.
func (p *filePicker) lines(th Theme, w int) []string {
	const show = 6
	label := " attach a file "
	hint := th.dim().Render("↑↓ choose · tab complete · enter attach · esc cancel")
	out := []string{th.accent().Render("──") + th.dim().Render(label) + hint + " " +
		th.accent().Render(strings.Repeat("─", max(0, w-3-len(label)-ansi.StringWidth(hint))))}
	p.in.SetWidth(max(10, w-4))
	out = append(out, " "+p.in.View())
	if len(p.matches) == 0 {
		return append(out, "   "+th.dim().Render("nothing here matches"))
	}
	from := max(0, min(p.cur-show/2, len(p.matches)-show))
	for i := from; i < len(p.matches) && i < from+show; i++ {
		name := filepath.Base(strings.TrimSuffix(p.matches[i], "/"))
		if strings.HasSuffix(p.matches[i], "/") {
			name += "/"
		}
		row := "   " + th.dim().Render(fit(name, w-4))
		if i == p.cur {
			row = " " + th.accent().Bold(true).Render("› ") + th.text().Bold(true).Render(fit(name, w-4))
		}
		out = append(out, row)
	}
	if rest := len(p.matches) - from - show; rest > 0 {
		out = append(out, "   "+th.faint().Render(fmt.Sprintf("… %d more", rest)))
	}
	return out
}

// ---- saving attachments ----

type savedMsg struct {
	paths []string
	err   error
}

// downloadDir is where attachments are saved: the desktop's download folder.
func downloadDir() string {
	if d := os.Getenv("XDG_DOWNLOAD_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	if out, err := os.ReadFile(filepath.Join(home, ".config", "user-dirs.dirs")); err == nil {
		for _, ln := range strings.Split(string(out), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(ln), "XDG_DOWNLOAD_DIR="); ok {
				v = strings.Trim(v, `"`)
				v = strings.Replace(v, "$HOME", home, 1)
				if filepath.IsAbs(v) {
					return v
				}
			}
		}
	}
	return filepath.Join(home, "Downloads")
}

// freshFile creates dir/name, or "name (2).ext" and so on when that exists.
func freshFile(dir, name string) (*os.File, error) {
	name = filepath.Base(strings.ReplaceAll(name, "\x00", ""))
	if name == "." || name == "/" || name == "" {
		name = "attachment"
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		try := name
		if i > 1 {
			try = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		f, err := os.OpenFile(filepath.Join(dir, try), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil || !os.IsExist(err) || i > 999 {
			return f, err
		}
	}
}

// save downloads a line's attachments into dir.
func (m *Model) save(atts []bc.Attachment, dir string) tea.Cmd {
	c := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return savedMsg{err: err}
		}
		var paths []string
		for _, a := range atts {
			f, err := freshFile(dir, a.Name)
			if err != nil {
				return savedMsg{paths: paths, err: err}
			}
			err = c.Save(ctx, a.URL, f)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				os.Remove(f.Name()) // not a half-written file
				return savedMsg{paths: paths, err: err}
			}
			paths = append(paths, f.Name())
		}
		return savedMsg{paths: paths}
	}
}

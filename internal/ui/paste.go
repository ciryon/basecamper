package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/bmp"

	tea "charm.land/bubbletea/v2"
)

// pasteDirPrefix names the temporary folders that hold pasted pictures.
const pasteDirPrefix = "basecamper-paste-"

// clip is what the system clipboard holds, as far as basecamper cares.
type clip struct {
	data  []byte // a picture
	mime  string
	files string // files copied in a file manager, as a list of addresses
	text  string
}

// clipMsg is the outcome of looking for something to attach.
type clipMsg struct {
	key   string
	files []string
	text  string // plain text to type, when that is what the clipboard held
	err   error
}

// stray reports control characters that do not belong in a message.
func stray(r rune) bool {
	return r == utf8.RuneError || r == 0x7f || (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x80 && r < 0xa0)
}

// notText reports whether a paste is the bytes of a file rather than writing.
func notText(s string) bool {
	if s == "" {
		return false
	}
	if strings.IndexByte(s, 0) >= 0 {
		return true
	}
	if strings.HasPrefix(http.DetectContentType([]byte(s)), "image/") {
		return true
	}
	bad, n := 0, 0
	for _, r := range strings.ReplaceAll(s, "\r\n", "\n") {
		n++
		if stray(r) && r != '\r' {
			bad++
		}
	}
	return bad > 2 && bad*20 > n // several, and more than one in twenty
}

// cleanPaste drops the odd control character from pasted writing.
func cleanPaste(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return strings.Map(func(r rune) rune {
		if stray(r) {
			return -1
		}
		return r
	}, s)
}

var pictureExt = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/bmp": ".bmp",
}

// savePicture writes a pasted picture to a temporary file, to be attached
// like any other. It refuses bytes that are not a whole picture.
func savePicture(data []byte) (string, error) {
	kind := http.DetectContentType(data)
	ext, ok := pictureExt[kind]
	if !ok {
		return "", errors.New("not a picture")
	}
	if _, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil {
		return "", errors.New("the picture arrived damaged")
	}
	dir, err := os.MkdirTemp("", pasteDirPrefix)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "pasted-"+time.Now().Format("2006-01-02-150405")+ext)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return path, nil
}

// dropPasted removes a pasted picture's temporary file once it is not needed.
func dropPasted(path string) {
	if dir := filepath.Dir(path); strings.HasPrefix(filepath.Base(dir), pasteDirPrefix) {
		os.RemoveAll(dir)
	}
}

// readClipboard asks the desktop what is on the clipboard: Wayland, X11 or
// macOS. Tests replace it.
var readClipboard = func(ctx context.Context) (clip, error) {
	run := func(name string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stderr = nil
		return cmd.Output()
	}
	have := func(name string) bool { _, err := exec.LookPath(name); return err == nil }
	pick := func(types string, get func(t string) ([]byte, error)) (clip, error) {
		offered := map[string]bool{}
		for _, t := range strings.Fields(types) {
			offered[t] = true
		}
		for _, t := range []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"} {
			if offered[t] {
				data, err := get(t)
				if err == nil && len(data) > 0 {
					return clip{data: data, mime: t}, nil
				}
			}
		}
		if offered["text/uri-list"] {
			if data, err := get("text/uri-list"); err == nil && len(data) > 0 {
				return clip{files: string(data)}, nil
			}
		}
		for _, t := range []string{"text/plain;charset=utf-8", "UTF8_STRING", "text/plain", "STRING"} {
			if offered[t] {
				if data, err := get(t); err == nil {
					return clip{text: string(data)}, nil
				}
			}
		}
		return clip{}, nil
	}
	switch {
	case os.Getenv("WAYLAND_DISPLAY") != "" && have("wl-paste"):
		types, err := run("wl-paste", "--list-types")
		if err != nil {
			return clip{}, nil // an empty clipboard
		}
		return pick(string(types), func(t string) ([]byte, error) { return run("wl-paste", "--no-newline", "--type", t) })
	case os.Getenv("DISPLAY") != "" && have("xclip"):
		types, err := run("xclip", "-selection", "clipboard", "-t", "TARGETS", "-o")
		if err != nil {
			return clip{}, nil
		}
		return pick(string(types), func(t string) ([]byte, error) { return run("xclip", "-selection", "clipboard", "-t", t, "-o") })
	case have("pngpaste"):
		if data, err := run("pngpaste", "-"); err == nil && len(data) > 0 {
			return clip{data: data, mime: "image/png"}, nil
		}
		if have("pbpaste") {
			data, _ := run("pbpaste")
			return clip{text: string(data)}, nil
		}
		return clip{}, nil
	}
	return clip{}, errors.New("no way to read the clipboard here (needs wl-paste, xclip or pngpaste)")
}

// attachPasted turns a paste that is not writing into an attachment: the
// pasted bytes when they are a whole picture, else whatever the clipboard
// holds. withText also hands back plain text, for the paste key.
func (m *Model) attachPasted(pasted string, withText bool) tea.Cmd {
	key := m.chat.room.Key()
	return func() tea.Msg {
		if pasted != "" {
			if path, err := savePicture([]byte(pasted)); err == nil {
				return clipMsg{key: key, files: []string{path}}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, err := readClipboard(ctx)
		switch {
		case err != nil:
			return clipMsg{key: key, err: err}
		case len(c.data) > maxUpload:
			return clipMsg{key: key, err: fmt.Errorf("the picture is larger than %s", humanSize(maxUpload))}
		case len(c.data) > 0:
			path, err := savePicture(c.data)
			if err != nil {
				return clipMsg{key: key, err: err}
			}
			return clipMsg{key: key, files: []string{path}}
		case c.files != "":
			var lines []string
			for _, l := range strings.Split(c.files, "\n") {
				if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
					lines = append(lines, l)
				}
			}
			if files := droppedFiles(strings.Join(lines, "\n")); len(files) > 0 {
				return clipMsg{key: key, files: files}
			}
		case withText && strings.TrimSpace(c.text) != "" && !notText(c.text):
			if files := droppedFiles(c.text); len(files) > 0 {
				return clipMsg{key: key, files: files}
			}
			return clipMsg{key: key, text: cleanPaste(c.text)}
		}
		return clipMsg{key: key, err: errors.New("no picture or file on the clipboard")}
	}
}

// canAttach reports whether a paste may become an attachment right now.
func (m *Model) canAttach() bool {
	c := m.chat
	return c != nil && c.canWrite && c.picker == nil && c.react == nil && c.search == nil &&
		m.switcher == nil && !m.help && m.focus != focusSidebar
}

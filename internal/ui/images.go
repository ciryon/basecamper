package ui

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/ciryon/basecamper/internal/bc"
)

const (
	thumbRows = 8   // rows a thumbnail takes in the transcript
	thumbMaxW = 640 // pixels; pictures are scaled down to this before display
	thumbMaxH = 400
)

// thumb is a picture being fetched, fetched, or failed.
type thumb struct {
	img    image.Image
	failed bool
}

type imageMsg struct {
	url string
	img image.Image
	err error
}

// placed is a thumbnail's position inside the transcript area.
type placed struct {
	url  string
	x, y int
}

func isImage(a bc.Attachment) bool {
	return a.URL != "" && strings.HasPrefix(a.ContentType, "image/")
}

// loadImages starts fetching the pictures in c that are not known yet.
func (m *Model) loadImages(c *chatView) tea.Cmd {
	if !m.Images {
		return nil
	}
	var cmds []tea.Cmd
	for _, l := range c.lines {
		for _, a := range l.Attachments {
			if !isImage(a) || m.thumbs[a.URL] != nil {
				continue
			}
			m.thumbs[a.URL] = &thumb{}
			cmds = append(cmds, m.fetchImage(a.URL))
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) fetchImage(url string) tea.Cmd {
	c := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		data, err := c.Download(ctx, url)
		if err != nil {
			return imageMsg{url: url, err: err}
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return imageMsg{url: url, err: err}
		}
		return imageMsg{url: url, img: shrink(img)}
	}
}

// shrink scales img down to thumbnail size; small pictures are left alone.
func shrink(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= thumbMaxW && h <= thumbMaxH || w == 0 || h == 0 {
		return img
	}
	scale := min(float64(thumbMaxW)/float64(w), float64(thumbMaxH)/float64(h))
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// viewImages turns the open chat's placed thumbnails into screen images.
// x0,y0 is the transcript area's top-left cell; w,h its size.
func (m *Model) viewImages(c *chatView, x0, y0, w, h int) []tea.Image {
	if !m.Images || len(c.placed) == 0 {
		return nil
	}
	clip := image.Rect(x0, y0, x0+w, y0+h)
	cw, ch := m.cellW, m.cellH
	if cw <= 0 || ch <= 0 {
		cw, ch = 10, 20
	}
	var out []tea.Image
	for _, p := range c.placed {
		t := m.thumbs[p.url]
		if t == nil || t.img == nil {
			continue
		}
		b := t.img.Bounds()
		rows := thumbRows
		cols := max(1, rows*ch*b.Dx()/(max(1, b.Dy())*cw))
		if avail := w - p.x - 1; cols > avail {
			cols = max(1, avail)
			rows = max(1, cols*cw*b.Dy()/(max(1, b.Dx())*ch))
		}
		out = append(out, tea.Image{
			Image: t.img, Key: p.url,
			X: x0 + p.x, Y: y0 + p.y, Width: cols, Height: rows,
			Clip: &clip,
		})
	}
	return out
}

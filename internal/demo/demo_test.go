package demo

import (
	"bytes"
	"context"
	"image"
	_ "image/png"
	"strings"
	"testing"

	"github.com/ciryon/basecamper/internal/bc"
)

func TestDemoAccountHangsTogether(t *testing.T) {
	c := New()
	ctx := context.Background()
	fires, _ := c.Campfires(ctx)
	pings, _ := c.Pings(ctx)
	if len(fires) == 0 || len(pings) == 0 {
		t.Fatalf("empty demo: %d campfires, %d pings", len(fires), len(pings))
	}
	for _, r := range append(fires, pings...) {
		lines, _, err := c.Lines(ctx, r, 1)
		if err != nil || len(lines) == 0 {
			t.Errorf("room %d: %d lines, %v", r.ID, len(lines), err)
		}
		for _, l := range lines {
			urls := []string{l.Author.Avatar}
			for _, a := range l.Attachments {
				urls = append(urls, a.URL)
			}
			for _, u := range urls {
				b, err := c.Download(ctx, u)
				if err != nil {
					t.Errorf("room %d: %s: %v", r.ID, u, err)
				} else if strings.HasSuffix(u, ".png") || strings.Contains(u, "avatar") {
					if _, _, err := image.Decode(bytes.NewReader(b)); err != nil {
						t.Errorf("%s does not decode: %v", u, err)
					}
				}
			}
		}
	}
	var _ bc.Client = c
	l, err := c.Post(ctx, fires[0], `a < b <bc-attachment sgid="demo-2"></bc-attachment>`, true, "")
	if err != nil || !strings.Contains(l.Content, "Maya Lindqvist") {
		t.Errorf("mention not named: %q %v", l.Content, err)
	}
	l, _ = c.Post(ctx, fires[0], "a < b", false, "")
	if l.Content != "a &lt; b" {
		t.Errorf("plain text not escaped: %q", l.Content)
	}
}

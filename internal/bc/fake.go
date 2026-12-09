package bc

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Fake is an in-memory Client for tests.
type Fake struct {
	mu        sync.Mutex
	MeP       Person
	ProjectsL []Project
	Fires     []Room
	PingsL    []Room
	RoomLines map[int64][]Line // by room ID, oldest first
	PageSize  int
	PostErr   error
	Files     map[string][]byte
	Posted    []string // "roomID:text" for every post that reached the fake
	nextID    int64
}

func (f *Fake) Me(context.Context) (Person, error)          { return f.MeP, nil }
func (f *Fake) Projects(context.Context) ([]Project, error) { return f.ProjectsL, nil }
func (f *Fake) Campfires(context.Context) ([]Room, error)   { return f.Fires, nil }
func (f *Fake) Pings(context.Context) ([]Room, error)       { return f.PingsL, nil }
func (f *Fake) Unreads(context.Context) (map[string]int, error) {
	return map[string]int{}, nil
}

// Files maps URL to content for Download.
func (f *Fake) Download(_ context.Context, url string) ([]byte, error) {
	if b, ok := f.Files[url]; ok {
		return b, nil
	}
	return nil, errors.New("not found")
}

func (f *Fake) Lines(_ context.Context, room Room, page int) ([]Line, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := f.RoomLines[room.ID]
	size := f.PageSize
	if size <= 0 {
		size = 15
	}
	end := len(all) - (page-1)*size
	if end <= 0 {
		return nil, false, nil
	}
	start := max(0, end-size)
	return append([]Line(nil), all[start:end]...), start > 0, nil
}

func (f *Fake) Post(_ context.Context, room Room, text string, _ bool, _ string) (Line, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.PostErr != nil {
		return Line{}, f.PostErr
	}
	if f.RoomLines == nil {
		return Line{}, errors.New("no rooms")
	}
	f.nextID++
	l := Line{ID: 1_000_000 + f.nextID, Author: f.MeP, At: time.Now(), Content: text, Rich: true}
	f.RoomLines[room.ID] = append(f.RoomLines[room.ID], l)
	f.Posted = append(f.Posted, itoa(room.ID)+":"+text)
	return l, nil
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

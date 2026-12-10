package bc

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// Fake is an in-memory Client for tests.
type Fake struct {
	mu         sync.Mutex
	MeP        Person
	ProjectsL  []Project
	Fires      []Room
	PingsL     []Room
	RoomLines  map[int64][]Line // by room ID, oldest first
	PageSize   int
	PostErr    error
	Files      map[string][]byte
	UnreadMap  map[string]int // what Basecamp calls unread, by Room.Key()
	MarkedRead []string       // rooms MarkRead cleared
	Posted     []string       // "roomID:text" for every post that reached the fake
	Edited     []string       // "lineID:html" for every edit
	Uploaded   []string       // "roomID:name:contentType:size" for every upload
	EditErr    error
	BoostsBy   map[int64][]Boost // reactions, by line ID
	nextID     int64
}

func (f *Fake) Me(context.Context) (Person, error)          { return f.MeP, nil }
func (f *Fake) Projects(context.Context) ([]Project, error) { return f.ProjectsL, nil }
func (f *Fake) Campfires(context.Context) ([]Room, error)   { return f.Fires, nil }
func (f *Fake) Pings(context.Context) ([]Room, error)       { return f.PingsL, nil }
func (f *Fake) Unreads(context.Context) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]int{}
	for k, v := range f.UnreadMap {
		out[k] = v
	}
	return out, nil
}

func (f *Fake) MarkRead(_ context.Context, room Room) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.UnreadMap[room.Key()] > 0 {
		delete(f.UnreadMap, room.Key())
		f.MarkedRead = append(f.MarkedRead, room.Key())
	}
	return nil
}

// Files maps URL to content for Download.
func (f *Fake) Download(_ context.Context, url string) ([]byte, error) {
	if b, ok := f.Files[url]; ok {
		return b, nil
	}
	return nil, errors.New("not found")
}

func (f *Fake) Avatar(ctx context.Context, url string) ([]byte, error) { return f.Download(ctx, url) }

func (f *Fake) Save(_ context.Context, url string, w io.Writer) error {
	b, ok := f.Files[url]
	if !ok {
		return errors.New("not found")
	}
	_, err := w.Write(b)
	return err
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
	out := append([]Line(nil), all[start:end]...)
	for i := range out {
		if n := len(f.BoostsBy[out[i].ID]); n > 0 {
			out[i].Boosts = n
		}
	}
	return out, start > 0, nil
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

func (f *Fake) Edit(_ context.Context, room Room, lineID int64, html string) (Line, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.EditErr != nil {
		return Line{}, f.EditErr
	}
	for i, l := range f.RoomLines[room.ID] {
		if l.ID == lineID {
			l.Content, l.Rich = html, true
			f.RoomLines[room.ID][i] = l
			f.Edited = append(f.Edited, itoa(lineID)+":"+html)
			return l, nil
		}
	}
	return Line{}, errors.New("no such line")
}

func (f *Fake) Upload(_ context.Context, room Room, name, contentType string, data io.Reader) (Line, error) {
	b, err := io.ReadAll(data)
	if err != nil {
		return Line{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.PostErr != nil {
		return Line{}, f.PostErr
	}
	f.nextID++
	url := "fake://upload/" + itoa(f.nextID) + "/" + name
	if f.Files == nil {
		f.Files = map[string][]byte{}
	}
	f.Files[url] = b // so the file can be shown and downloaded again
	l := Line{ID: 1_000_000 + f.nextID, Author: f.MeP, At: time.Now(), Rich: true,
		Attachments: []Attachment{{Name: name, ContentType: contentType, Size: int64(len(b)), URL: url}}}
	if f.RoomLines == nil {
		f.RoomLines = map[int64][]Line{}
	}
	f.RoomLines[room.ID] = append(f.RoomLines[room.ID], l)
	f.Uploaded = append(f.Uploaded, itoa(room.ID)+":"+name+":"+contentType+":"+itoa(int64(len(b))))
	return l, nil
}

func (f *Fake) Boosts(_ context.Context, lineID int64) ([]Boost, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Boost(nil), f.BoostsBy[lineID]...), nil
}

func (f *Fake) Boost(_ context.Context, _ Room, lineID int64, content string) (Boost, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.PostErr != nil {
		return Boost{}, f.PostErr
	}
	f.nextID++
	b := Boost{ID: 2_000_000 + f.nextID, Content: content, By: f.MeP}
	if f.BoostsBy == nil {
		f.BoostsBy = map[int64][]Boost{}
	}
	f.BoostsBy[lineID] = append(f.BoostsBy[lineID], b)
	return b, nil
}

func (f *Fake) Unboost(_ context.Context, _ Room, boostID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, bs := range f.BoostsBy {
		for i, b := range bs {
			if b.ID == boostID {
				f.BoostsBy[id] = append(bs[:i:i], bs[i+1:]...)
				return nil
			}
		}
	}
	return errors.New("no such boost")
}

// Add appends a line to a room, as if someone else had written it.
func (f *Fake) Add(roomID int64, l Line) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if l.ID == 0 {
		f.nextID++
		l.ID = 1_000_000 + f.nextID
	}
	if f.RoomLines == nil {
		f.RoomLines = map[int64][]Line{}
	}
	f.RoomLines[roomID] = append(f.RoomLines[roomID], l)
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

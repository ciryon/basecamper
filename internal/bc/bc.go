// Package bc is basecamper's view of Basecamp: a small interface the UI uses,
// implemented over the official SDK (sdk.go) and by a fake for tests (fake.go).
package bc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
)

// Kind tells a project campfire from a ping.
type Kind int

const (
	Campfire Kind = iota
	Ping
)

// Person is someone who wrote a line or takes part in a ping.
type Person struct {
	ID     int64
	Name   string
	SGID   string // attachable_sgid, used for @mentions
	Avatar string // address of the person's picture
}

// Room is a chat: a project's campfire or a ping.
type Room struct {
	Kind      Kind
	ID        int64 // campfire (chat transcript) ID
	BucketID  int64 // project ID, or the ping's circle ID
	Title     string
	Project   string // project name for campfires
	AppURL    string
	UpdatedAt time.Time
	People    []Person // pings: the other people
}

// Key identifies a room across refreshes.
func (r Room) Key() string { return fmt.Sprintf("%d/%d", r.Kind, r.ID) }

// Attachment is a file on a line.
type Attachment struct {
	Name        string
	ContentType string
	Size        int64
	URL         string
}

// Line is one chat message.
type Line struct {
	ID          int64
	Author      Person
	At          time.Time
	Content     string // HTML for rich lines, plain text otherwise
	Rich        bool
	Attachments []Attachment
	Boosts      int
	AppURL      string
	QuoteAuthor string // set when the line replies to another
	QuoteText   string
}

// Boost is a reaction to a line: an emoji or a few words.
type Boost struct {
	ID      int64
	Content string
	By      Person
}

// Tool is an entry in a project's dock.
type Tool struct {
	ID     int64
	Name   string // API name: chat, todoset, message_board ...
	Title  string
	AppURL string
}

// Project is a Basecamp project with its enabled tools.
type Project struct {
	ID          int64
	Name        string
	Description string
	Starred     bool
	AppURL      string
	Tools       []Tool
}

// Client is everything the UI needs from Basecamp.
type Client interface {
	Me(ctx context.Context) (Person, error)
	Projects(ctx context.Context) ([]Project, error)
	Campfires(ctx context.Context) ([]Room, error)
	Pings(ctx context.Context) ([]Room, error)
	// Lines returns one page of a room's lines, oldest first. Page 1 is the
	// newest page. more reports whether older pages exist.
	Lines(ctx context.Context, room Room, page int) (lines []Line, more bool, err error)
	// Post sends a line; html says content is HTML rather than plain text.
	// uuid makes a retry safe to repeat.
	Post(ctx context.Context, room Room, content string, html bool, uuid string) (Line, error)
	// Edit replaces the content of one of your own lines with html.
	Edit(ctx context.Context, room Room, lineID int64, html string) (Line, error)
	// Upload posts a file as a line of its own.
	Upload(ctx context.Context, room Room, name, contentType string, data io.Reader) (Line, error)
	// Download fetches an attachment (signed in), up to a size limit.
	Download(ctx context.Context, url string) ([]byte, error)
	// Boosts lists the reactions to a line, oldest first.
	Boosts(ctx context.Context, lineID int64) ([]Boost, error)
	// Boost reacts to a line with an emoji or a few words.
	Boost(ctx context.Context, room Room, lineID int64, content string) (Boost, error)
	// Unboost takes back one of your own reactions.
	Unboost(ctx context.Context, room Room, boostID int64) error
	// Avatar fetches a person's picture from its public address.
	Avatar(ctx context.Context, url string) ([]byte, error)
	// Save writes a whole attachment to w, however large.
	Save(ctx context.Context, url string, w io.Writer) error
	// MarkRead tells Basecamp the room has been read. It does nothing when
	// the last Unreads call did not list the room.
	MarkRead(ctx context.Context, room Room) error
	// Unreads maps Room.Key() to an unread count.
	Unreads(ctx context.Context) (map[string]int, error)
}

// ErrReadOnly is returned when the write guard refuses a post.
var ErrReadOnly = errors.New("read-only here: this room is not in write_allow")

// Guard wraps a Client so that posts, edits and uploads only reach projects in allow.
// An empty allow list means no restriction.
func Guard(c Client, allow []int64) Client {
	if len(allow) == 0 {
		return c
	}
	return guarded{Client: c, allow: allow}
}

type guarded struct {
	Client
	allow []int64
}

func (g guarded) Post(ctx context.Context, room Room, content string, html bool, uuid string) (Line, error) {
	if !CanWrite(room, g.allow) {
		return Line{}, ErrReadOnly
	}
	return g.Client.Post(ctx, room, content, html, uuid)
}

func (g guarded) Edit(ctx context.Context, room Room, lineID int64, html string) (Line, error) {
	if !CanWrite(room, g.allow) {
		return Line{}, ErrReadOnly
	}
	return g.Client.Edit(ctx, room, lineID, html)
}

func (g guarded) Upload(ctx context.Context, room Room, name, contentType string, data io.Reader) (Line, error) {
	if !CanWrite(room, g.allow) {
		return Line{}, ErrReadOnly
	}
	return g.Client.Upload(ctx, room, name, contentType, data)
}

func (g guarded) Boost(ctx context.Context, room Room, lineID int64, content string) (Boost, error) {
	if !CanWrite(room, g.allow) {
		return Boost{}, ErrReadOnly
	}
	return g.Client.Boost(ctx, room, lineID, content)
}

func (g guarded) Unboost(ctx context.Context, room Room, boostID int64) error {
	if !CanWrite(room, g.allow) {
		return ErrReadOnly
	}
	return g.Client.Unboost(ctx, room, boostID)
}

// CanWrite reports whether posting in room is permitted by allow.
func CanWrite(room Room, allow []int64) bool {
	if len(allow) == 0 {
		return true
	}
	return room.Kind == Campfire && slices.Contains(allow, room.BucketID)
}

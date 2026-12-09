package bc

import (
	"context"
	"io"
	"regexp"
	"sort"
	"strconv"

	"github.com/basecamp/basecamp-sdk/go/pkg/basecamp"
)

// SDK implements Client over the official Basecamp Go SDK.
type SDK struct {
	ac *basecamp.AccountClient
}

// NewSDK builds a client for one account.
func NewSDK(baseURL, account, cacheDir string, tokens basecamp.TokenProvider) *SDK {
	cfg := basecamp.DefaultConfig()
	if baseURL != "" {
		cfg.BaseURL = baseURL
	}
	cfg.CacheDir = cacheDir
	cfg.CacheEnabled = true
	client := basecamp.NewClient(cfg, tokens,
		basecamp.WithCache(basecamp.NewCache(cacheDir)),
		basecamp.WithUserAgent("basecamper"),
	)
	return &SDK{ac: client.ForAccount(account)}
}

func clean(s string) string { return CleanName(s) }

func person(p *basecamp.Person) Person {
	if p == nil {
		return Person{Name: "Someone"}
	}
	return Person{ID: p.ID, Name: clean(p.Name), SGID: p.AttachableSGID}
}

func (s *SDK) Me(ctx context.Context) (Person, error) {
	p, err := s.ac.People().Me(ctx)
	if err != nil {
		return Person{}, err
	}
	return person(p), nil
}

func (s *SDK) Projects(ctx context.Context) ([]Project, error) {
	res, err := s.ac.Projects().List(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(res.Projects))
	for _, p := range res.Projects {
		pr := Project{ID: p.ID, Name: clean(p.Name), Description: Clean(p.Description), Starred: p.Starred, AppURL: p.AppURL}
		dock := append([]basecamp.DockItem(nil), p.Dock...)
		sort.SliceStable(dock, func(i, j int) bool {
			pi, pj := 1<<30, 1<<30
			if dock[i].Position != nil {
				pi = *dock[i].Position
			}
			if dock[j].Position != nil {
				pj = *dock[j].Position
			}
			return pi < pj
		})
		for _, d := range dock {
			if d.Enabled {
				pr.Tools = append(pr.Tools, Tool{ID: d.ID, Name: d.Name, Title: clean(d.Title), AppURL: d.AppURL})
			}
		}
		out = append(out, pr)
	}
	return out, nil
}

func (s *SDK) Campfires(ctx context.Context) ([]Room, error) {
	res, err := s.ac.Campfires().List(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := make([]Room, 0, len(res.Campfires))
	for _, c := range res.Campfires {
		r := Room{Kind: Campfire, ID: c.ID, Title: clean(c.Title), AppURL: c.AppURL, UpdatedAt: c.UpdatedAt}
		if c.Bucket != nil {
			if c.Bucket.Type != "" && c.Bucket.Type != "Project" {
				continue // pings and other non-project chats are listed elsewhere
			}
			r.BucketID, r.Project = c.Bucket.ID, clean(c.Bucket.Name)
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *SDK) Pings(ctx context.Context) ([]Room, error) {
	pings, err := s.ac.Pings().List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Room, 0, len(pings))
	for i := range pings {
		p := &pings[i]
		id, ok := p.CampfireID()
		if !ok {
			continue
		}
		r := Room{Kind: Ping, ID: id, BucketID: p.ID, Title: clean(p.Title), AppURL: p.AppURL, UpdatedAt: p.UpdatedAt}
		for j := range p.People {
			r.People = append(r.People, person(&p.People[j]))
		}
		out = append(out, r)
	}
	return out, nil
}

func line(l basecamp.CampfireLine) Line {
	out := Line{
		ID: l.ID, Author: person(l.Creator), At: l.CreatedAt, Content: Clean(l.Content),
		// The API returns HTML for every line type: plain lines come escaped
		// and auto-linked.
		Rich: true, Boosts: l.BoostsCount, AppURL: l.AppURL,
	}
	for _, a := range l.Attachments {
		name := a.Filename
		if name == "" {
			name = a.Title
		}
		url := a.DownloadURL // the API URL; a.URL is a browser preview
		if url == "" {
			url = a.URL
		}
		out.Attachments = append(out.Attachments, Attachment{Name: clean(name), ContentType: a.ContentType, Size: a.ByteSize, URL: url})
	}
	if o := l.Original; o != nil {
		out.QuoteAuthor = person(o.Creator).Name
		out.QuoteText = o.Excerpt
		if out.QuoteText == "" {
			out.QuoteText = o.Title
		}
		out.QuoteText = Clean(out.QuoteText)
	}
	return out
}

func (s *SDK) Lines(ctx context.Context, room Room, page int) ([]Line, bool, error) {
	if page < 1 {
		page = 1
	}
	res, err := s.ac.Campfires().ListLines(ctx, room.ID, &basecamp.CampfireLineListOptions{
		Sort: "created_at", Direction: "desc", Page: page,
	})
	if err != nil {
		return nil, false, err
	}
	n := len(res.Lines)
	out := make([]Line, n)
	for i, l := range res.Lines {
		out[n-1-i] = line(l) // newest-first on the wire, oldest-first for us
	}
	return out, n > 0 && res.Meta.Truncated || n >= 15, nil
}

func (s *SDK) Post(ctx context.Context, room Room, content string, html bool, uuid string) (Line, error) {
	opts := &basecamp.CreateLineOptions{UUID: uuid}
	if html {
		opts.ContentType = "text/html"
	}
	l, err := s.ac.Campfires().CreateLine(ctx, room.ID, content, opts)
	if err != nil {
		return Line{}, err
	}
	return line(*l), nil
}

// maxDownload caps what Download reads; thumbnails do not need more.
const maxDownload = 25 << 20

func (s *SDK) Download(ctx context.Context, url string) ([]byte, error) {
	res, err := s.ac.DownloadURL(ctx, url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, maxDownload))
}

var (
	chatURL   = regexp.MustCompile(`/chats/(\d+)`)
	circleURL = regexp.MustCompile(`/circles/(\d+)`)
)

func (s *SDK) Unreads(ctx context.Context) (map[string]int, error) {
	res, err := s.ac.MyNotifications().Get(ctx, 1)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, n := range res.Unreads {
		count := int(n.UnreadCount)
		if count < 1 {
			count = 1
		}
		if m := chatURL.FindStringSubmatch(n.AppURL); m != nil {
			id, _ := strconv.ParseInt(m[1], 10, 64)
			out[Room{Kind: Campfire, ID: id}.Key()] += count
			out[Room{Kind: Ping, ID: id}.Key()] += count
		} else if m := circleURL.FindStringSubmatch(n.AppURL); m != nil {
			id, _ := strconv.ParseInt(m[1], 10, 64)
			out["circle/"+strconv.FormatInt(id, 10)] += count
		}
	}
	return out, nil
}

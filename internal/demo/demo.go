// Package demo is a made-up Basecamp account held in memory, for trying
// basecamper and for screenshots. Nothing in it reaches Basecamp.
package demo

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/png"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ciryon/basecamper/internal/bc"
)

// Client is the demo account. Posting, editing and uploading work and stay
// in memory; someone answers a little after you write.
type Client struct {
	*bc.Fake
	people []bc.Person
	mu     sync.Mutex
	turn   int
}

func person(id int64, name string) bc.Person {
	return bc.Person{ID: id, Name: name, SGID: fmt.Sprintf("demo-%d", id), Avatar: fmt.Sprintf("demo://avatar/%d", id)}
}

func mention(p bc.Person) string {
	return `<bc-attachment sgid="` + p.SGID + `" content-type="application/vnd.basecamp.mention"><figcaption>` + html.EscapeString(p.Name) + `</figcaption></bc-attachment>`
}

// New builds the demo account as of now.
func New() *Client {
	now := time.Now()
	me := person(1, "Sam Carter")
	maya := person(2, "Maya Lindqvist")
	tom := person(3, "Tom Okafor")
	priya := person(4, "Priya Nair")
	jonas := person(5, "Jonas Berg")
	lena := person(6, "Lena Fischer")
	people := []bc.Person{me, maya, tom, priya, jonas, lena}

	files := map[string][]byte{
		"demo://file/chart.png":   encode(chart()),
		"demo://file/sunrise.png": encode(sunrise()),
		"demo://file/notes.txt":   []byte("Launch checklist\n\n- press kit\n- changelog\n- status page\n"),
	}
	hues := []float64{0, 205, 150, 25, 275, 330, 95}
	for i, p := range people {
		files[p.Avatar] = encode(face(hues[i%len(hues)]))
	}

	tools := func(base int64, names ...string) []bc.Tool {
		titles := map[string]string{"chat": "Campfire", "message_board": "Message Board", "todoset": "To-dos", "schedule": "Schedule", "vault": "Docs & Files", "kanban_board": "Card Table", "questionnaire": "Automatic Check-ins"}
		var out []bc.Tool
		for i, n := range names {
			out = append(out, bc.Tool{ID: base + int64(i), Name: n, Title: titles[n]})
		}
		return out
	}
	projects := []bc.Project{
		{ID: 100, Name: "Website relaunch", Description: "New site, new story, live in March", Starred: true, Tools: tools(1000, "chat", "message_board", "todoset", "schedule", "vault", "kanban_board")},
		{ID: 200, Name: "Mobile app", Description: "iOS and Android, version 3", Starred: true, Tools: tools(2000, "chat", "todoset", "kanban_board", "vault")},
		{ID: 300, Name: "Company HQ", Description: "Announcements and everything else", Tools: tools(3000, "chat", "message_board", "schedule", "questionnaire")},
		{ID: 400, Name: "Customer support", Tools: tools(4000, "chat", "todoset", "vault")},
		{ID: 500, Name: "Marketing", Tools: tools(5000, "chat", "message_board", "schedule")},
		{ID: 600, Name: "Design system", Tools: tools(6000, "chat", "vault", "kanban_board")},
		{ID: 700, Name: "Hiring", Tools: tools(7000, "chat", "todoset")},
		{ID: 800, Name: "Offsite 2027", Tools: tools(8000, "chat", "schedule", "vault")},
	}

	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	fire := func(id, bucket int64, project string, at time.Time) bc.Room {
		return bc.Room{Kind: bc.Campfire, ID: id, BucketID: bucket, Title: "Campfire", Project: project, UpdatedAt: at}
	}
	fires := []bc.Room{
		fire(1000, 100, "Website relaunch", ago(2*time.Minute)),
		fire(2000, 200, "Mobile app", ago(9*time.Minute)),
		fire(3000, 300, "Company HQ", ago(40*time.Minute)),
		fire(4000, 400, "Customer support", ago(26*time.Hour)),
		fire(5000, 500, "Marketing", ago(2*24*time.Hour)),
		fire(6000, 600, "Design system", ago(3*24*time.Hour)),
		fire(7000, 700, "Hiring", ago(6*24*time.Hour)),
		fire(8000, 800, "Offsite 2027", ago(9*24*time.Hour)),
	}
	ping := func(id int64, at time.Time, with ...bc.Person) bc.Room {
		var names []string
		for _, p := range with {
			names = append(names, p.Name)
		}
		return bc.Room{Kind: bc.Ping, ID: id, BucketID: id + 1, Title: strings.Join(names, " + "), UpdatedAt: at, People: append([]bc.Person{me}, with...)}
	}
	pings := []bc.Room{
		ping(9100, ago(4*time.Minute), maya),
		ping(9200, ago(55*time.Minute), tom, priya),
		ping(9300, ago(3*time.Hour), jonas),
		ping(9400, ago(30*time.Hour), lena),
		ping(9500, ago(4*24*time.Hour), priya),
	}

	id := int64(10_000)
	say := func(p bc.Person, at time.Time, content string, atts ...bc.Attachment) bc.Line {
		id++
		return bc.Line{ID: id, Author: p, At: at, Content: content, Rich: true, Attachments: atts}
	}
	pic := func(name string) bc.Attachment {
		return bc.Attachment{Name: name, ContentType: "image/png", Size: int64(len(files["demo://file/"+name])), URL: "demo://file/" + name}
	}
	day := 24 * time.Hour
	lines := map[int64][]bc.Line{
		1000: {
			say(maya, ago(day+5*time.Hour), "Morning! The new homepage copy is in the doc. Have a look when you can."),
			say(tom, ago(day+5*time.Hour-2*time.Minute), "Reading it now. The first paragraph is <strong>much</strong> better."),
			say(me, ago(day+4*time.Hour), "Agreed. I would cut the second testimonial, three is plenty."),
			say(priya, ago(day+3*time.Hour), "<div>Staging is updated:</div><ul><li>new hero section</li><li>pricing table</li><li>dark mode, <em>finally</em></li></ul>"),
			say(jonas, ago(3*time.Hour), "Traffic since the teaser went out:", pic("chart.png")),
			say(maya, ago(3*time.Hour-time.Minute), "Look at that Thursday bump."),
			say(tom, ago(95*time.Minute), `<div>Build is green again. The fix was one line:</div><pre>cache.invalidate("pricing")</pre>`),
			say(priya, ago(50*time.Minute), `<div>Where we are before launch:</div><table><tr><th>Area</th><th>Owner</th><th>Status</th></tr><tr><td>Copy</td><td>Maya</td><td>done</td></tr><tr><td>Pricing page</td><td>Priya</td><td>review</td></tr><tr><td>Redirects</td><td>Tom</td><td>in progress</td></tr></table>`),
			say(lena, ago(12*time.Minute), mention(me)+" can you check the redirects list before we flip the switch? It is at <a href=\"https://example.com/redirects\">example.com/redirects</a>"),
			say(me, ago(10*time.Minute), "On it. Give me ten minutes."),
			say(maya, ago(2*time.Minute), "<blockquote>Give me ten minutes.</blockquote><div>Famous last words 😄</div>"),
		},
		2000: {
			say(jonas, ago(day+2*time.Hour), "Version 3.0.1 is in review with both stores."),
			say(priya, ago(4*time.Hour), "Crash rate is down to <strong>0.2%</strong> on the beta."),
			say(tom, ago(30*time.Minute), "New onboarding screens, morning light edition:", pic("sunrise.png")),
			say(lena, ago(9*time.Minute), "Love the colours. Ship it."),
		},
		3000: {
			say(lena, ago(2*day), "Reminder: the office is closed on Friday."),
			say(maya, ago(5*time.Hour), "Lunch and learn on Wednesday: <em>how we do support</em>. Bring questions."),
			say(jonas, ago(40*time.Minute), "Cake in the kitchen. It will not last."),
		},
		4000: {say(priya, ago(26*time.Hour), "Queue is empty. Nice work, everyone.")},
		5000: {say(maya, ago(2*day), "Newsletter goes out Tuesday at nine.")},
		6000: {say(lena, ago(3*day), "Button radius is now 6px everywhere.")},
		7000: {say(tom, ago(6*day), "Two strong candidates for the designer role.")},
		8000: {say(jonas, ago(9*day), "Lisbon or Copenhagen? Vote in the doc.")},
		9100: {
			say(maya, ago(2*time.Hour), "Do you have five minutes for the launch post?"),
			say(me, ago(110*time.Minute), "Sure, send it over."),
			say(maya, ago(100*time.Minute), "Here are my notes so far.", bc.Attachment{Name: "notes.txt", ContentType: "text/plain", Size: int64(len(files["demo://file/notes.txt"])), URL: "demo://file/notes.txt"}),
			say(maya, ago(4*time.Minute), "No rush, tomorrow is fine too."),
		},
		9200: {
			say(tom, ago(3*time.Hour), "Should we move the retro to Thursday?"),
			say(priya, ago(55*time.Minute), "Thursday works for me."),
		},
		9300: {say(jonas, ago(3*time.Hour), "Thanks for the review earlier!")},
		9400: {say(lena, ago(30*time.Hour), "Invoice sent, all good.")},
		9500: {say(priya, ago(4*day), "Back on Monday. Have a good weekend!")},
	}

	bid := int64(50_000)
	boosts := map[int64][]bc.Boost{}
	cheer := func(l bc.Line, content string, by ...bc.Person) {
		for _, p := range by {
			bid++
			boosts[l.ID] = append(boosts[l.ID], bc.Boost{ID: bid, Content: content, By: p})
		}
	}
	web := lines[1000]
	cheer(web[4], "🎉", maya, tom, lena) // the traffic chart
	cheer(web[4], "👏", priya)
	cheer(web[6], "👍", jonas, me) // the build fix
	cheer(web[10], "😂", tom, priya)
	cheer(lines[2000][2], "👏", lena, maya)

	return &Client{
		people: people,
		Fake: &bc.Fake{
			BoostsBy: boosts,
			MeP:      me, ProjectsL: projects, Fires: fires, PingsL: pings, RoomLines: lines, Files: files,
			UnreadMap: map[string]int{bc.Room{Kind: bc.Ping, ID: 9100}.Key(): 1, bc.Room{Kind: bc.Campfire, ID: 2000}.Key(): 2},
		},
	}
}

var mentionTag = regexp.MustCompile(`<bc-attachment sgid="([^"]*)"></bc-attachment>`)

// Post keeps the line in memory and has someone answer shortly after.
func (c *Client) Post(ctx context.Context, room bc.Room, content string, isHTML bool, uuid string) (bc.Line, error) {
	if !isHTML {
		content = strings.ReplaceAll(html.EscapeString(content), "\n", "<br>")
	}
	content = c.nameMentions(content)
	l, err := c.Fake.Post(ctx, room, content, true, uuid)
	if err == nil {
		c.answer(room)
	}
	return l, err
}

func (c *Client) Edit(ctx context.Context, room bc.Room, lineID int64, content string) (bc.Line, error) {
	return c.Fake.Edit(ctx, room, lineID, c.nameMentions(content))
}

// nameMentions gives the mention tags the UI sends the names Basecamp adds.
func (c *Client) nameMentions(content string) string {
	return mentionTag.ReplaceAllStringFunc(content, func(tag string) string {
		sgid := mentionTag.FindStringSubmatch(tag)[1]
		for _, p := range c.people {
			if p.SGID == sgid {
				return mention(p)
			}
		}
		return tag
	})
}

var replies = []string{
	"Sounds good to me.",
	"Nice, thanks!",
	"Ha, fair enough.",
	"Let me check and get back to you.",
	"<strong>Yes.</strong> Let's do that.",
	"Good call.",
}

func (c *Client) answer(room bc.Room) {
	c.mu.Lock()
	n := c.turn
	c.turn++
	c.mu.Unlock()
	who := c.people[1+n%(len(c.people)-1)]
	if room.Kind == bc.Ping && len(room.People) > 1 {
		who = room.People[1+n%(len(room.People)-1)]
	}
	time.AfterFunc(3*time.Second, func() {
		c.Fake.Add(room.ID, bc.Line{Author: who, At: time.Now(), Content: replies[n%len(replies)], Rich: true})
	})
}

// ---- pictures, drawn here so the demo needs no files ----

func encode(img image.Image) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func hsv(h, s, v float64) color.RGBA {
	h = math.Mod(h, 360) / 60
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h, 2)-1))
	var r, g, b float64
	switch int(h) {
	case 0:
		r, g = c, x
	case 1:
		r, g = x, c
	case 2:
		g, b = c, x
	case 3:
		g, b = x, c
	case 4:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := v - c
	return color.RGBA{uint8((r + m) * 255), uint8((g + m) * 255), uint8((b + m) * 255), 255}
}

// face draws a simple portrait: a head and shoulders on a coloured ground.
func face(hue float64) image.Image {
	const n = 128
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	bg, fg := hsv(hue, 0.55, 0.85), hsv(hue, 0.25, 1)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			c := bg
			dx, dy := float64(x-n/2), float64(y-n*42/100)
			if dx*dx+dy*dy < float64(n*n)/22 { // head
				c = fg
			}
			sx, sy := float64(x-n/2)/float64(n)*2.3, float64(y-n)/float64(n)*2.6
			if sx*sx+sy*sy < 1 && y > n*62/100 { // shoulders
				c = fg
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// chart draws a small bar chart.
func chart() image.Image {
	const w, h = 480, 270
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg, grid := color.RGBA{24, 26, 38, 255}, color.RGBA{52, 56, 78, 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := bg
			if y%54 == 26 && x > 30 && x < w-20 {
				c = grid
			}
			img.SetRGBA(x, y, c)
		}
	}
	bars := []float64{0.32, 0.41, 0.38, 0.86, 0.64, 0.58, 0.71}
	for i, v := range bars {
		x0 := 48 + i*60
		top := h - 30 - int(v*float64(h-70))
		col := hsv(215-float64(i)*6, 0.55, 0.95)
		if v > 0.8 {
			col = hsv(35, 0.75, 1)
		}
		for y := top; y < h-30; y++ {
			for x := x0; x < x0+38; x++ {
				img.SetRGBA(x, y, col)
			}
		}
	}
	return img
}

// sunrise draws a sky with a sun over hills.
func sunrise() image.Image {
	const w, h = 480, 270
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		t := float64(y) / h
		sky := hsv(250-t*225, 0.55-t*0.1, 0.55+t*0.45)
		for x := 0; x < w; x++ {
			c := sky
			dx, dy := float64(x-w*62/100), float64(y-h*58/100)
			if d := math.Sqrt(dx*dx + dy*dy); d < 38 {
				c = color.RGBA{255, 244, 214, 255}
			} else if d < 70 {
				f := (70 - d) / 32 * 0.5
				c = color.RGBA{uint8(float64(c.R) + (255-float64(c.R))*f), uint8(float64(c.G) + (236-float64(c.G))*f), uint8(float64(c.B) + (200-float64(c.B))*f), 255}
			}
			far := float64(h)*0.66 + 14*math.Sin(float64(x)/55) + 8*math.Sin(float64(x)/23+1)
			near := float64(h)*0.80 + 18*math.Sin(float64(x)/80+2)
			if float64(y) > far {
				c = color.RGBA{70, 62, 110, 255}
			}
			if float64(y) > near {
				c = color.RGBA{38, 36, 70, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

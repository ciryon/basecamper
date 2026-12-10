package ui

import (
	"html"
	"sort"
	"strings"

	"github.com/ciryon/basecamper/internal/bc"
)

// people are those who can be mentioned in the room: everyone who has written
// in the loaded transcript, plus the members of a ping.
func (c *chatView) people(me bc.Person) []bc.Person {
	seen := map[int64]bool{}
	var out []bc.Person
	add := func(p bc.Person) {
		if p.ID == 0 || p.SGID == "" || seen[p.ID] {
			return
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	for _, p := range c.room.People {
		add(p)
	}
	for i := len(c.lines) - 1; i >= 0; i-- { // most recent speakers first
		add(c.lines[i].Author)
	}
	add(me)
	return out
}

// mentionQuery reports the text after "@" in the word under the cursor.
func (c *chatView) mentionQuery() (string, bool) {
	w := c.ta.Word()
	if !strings.HasPrefix(w, "@") {
		return "", false
	}
	return w[1:], true
}

// matchPeople returns the people whose name starts with q, ignoring case.
func matchPeople(people []bc.Person, q string) []bc.Person {
	q = strings.ToLower(q)
	var out []bc.Person
	for _, p := range people {
		if strings.HasPrefix(strings.ToLower(p.Name), q) {
			out = append(out, p)
		}
	}
	return out
}

// completion is what tab should insert to finish the mention being typed.
func (c *chatView) completion(me bc.Person) string {
	q, ok := c.mentionQuery()
	if !ok {
		return ""
	}
	if ps := matchPeople(c.people(me), q); len(ps) > 0 {
		return ps[0].Name[len(q):]
	}
	return ""
}

// withMentions turns "@Name" for known people into Basecamp mentions. It
// returns the content to send and whether it is HTML; text without mentions
// is sent as it is.
func withMentions(text string, people []bc.Person) (string, bool) {
	if !strings.Contains(text, "@") {
		return text, false
	}
	out, found := mentionTags(html.EscapeString(text), people, html.EscapeString)
	if !found {
		return text, false
	}
	return strings.ReplaceAll(out, "\n", "<br>"), true
}

// mentionTags replaces "@Name" in escaped HTML text with mention tags. esc is
// how names were escaped in it.
func mentionTags(out string, people []bc.Person, esc func(string) string) (string, bool) {
	if !strings.Contains(out, "@") {
		return out, false
	}
	ps := append([]bc.Person(nil), people...)
	sort.SliceStable(ps, func(i, j int) bool { return len(ps[i].Name) > len(ps[j].Name) }) // longest names first
	found := false
	for _, p := range ps {
		needle := strings.ToLower("@" + esc(p.Name))
		tag := `<bc-attachment sgid="` + html.EscapeString(p.SGID) + `"></bc-attachment>`
		for from := 0; ; {
			i := strings.Index(strings.ToLower(out[from:]), needle)
			if i < 0 {
				break
			}
			i += from
			end := i + len(needle)
			// Not a mention when the name runs on into more letters ("@Piano").
			if end < len(out) && isWordByte(out[end]) {
				from = end
				continue
			}
			out = out[:i] + tag + out[end:]
			from = i + len(tag)
			found = true
		}
	}
	return out, found
}

func isWordByte(b byte) bool {
	return b == '_' || b >= 0x80 || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

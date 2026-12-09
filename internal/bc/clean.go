package bc

import "strings"

// Clean rewrites text so that every terminal agrees on how wide it is.
//
// Terminals, tmux and Bubble Tea's renderer measure some emoji differently
// (a renderer without Unicode mode 2027 counts code points; tmux and most
// terminals count what they draw). One disagreement shifts the rest of the
// row and breaks the borders, so the sequences they disagree on are reduced
// to a form they all measure alike:
//
//   - variation selectors, zero-width joiners, keycap marks and skin tones
//     are dropped ("❤\uFE0F" becomes "❤", a family becomes its members);
//   - the few emoji no form of which is measured consistently (✌ ☝ ✍ and
//     similar) are removed.
func Clean(s string) string {
	if isASCII(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == 0xFE0F, r == 0xFE0E, r == 0x200D, r == 0x20E3:
		case r >= 0x1F3FB && r <= 0x1F3FF: // skin tones
		case contested(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CleanName is Clean for names and titles, which should not keep the space
// that led up to a removed emoji.
func CleanName(s string) string {
	return strings.Join(strings.Fields(Clean(s)), " ")
}

// contested reports the emoji that tmux and terminals draw two cells wide
// while a code-point width table says one.
func contested(r rune) bool {
	switch r {
	case 0x261D, 0x26F9, 0x270C, 0x270D, 0x1F3CB, 0x1F3CC, 0x1F574, 0x1F575, 0x1F590:
		return true
	}
	return false
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

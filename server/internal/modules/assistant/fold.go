package assistant

import (
	"strings"
	"unicode"
)

var accents = map[rune]rune{
	'á': 'a', 'à': 'a', 'ä': 'a', 'â': 'a', 'ã': 'a',
	'é': 'e', 'è': 'e', 'ë': 'e', 'ê': 'e',
	'í': 'i', 'ì': 'i', 'ï': 'i', 'î': 'i',
	'ó': 'o', 'ò': 'o', 'ö': 'o', 'ô': 'o', 'õ': 'o',
	'ú': 'u', 'ù': 'u', 'ü': 'u', 'û': 'u',
	'ñ': 'n', 'ç': 'c',
}

// plain is s in lower case without accents (punctuation kept).
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		r = unicode.ToLower(r)
		if a, ok := accents[r]; ok {
			return a
		}
		return r
	}, s)
}

// fold is plain(s) with every run of characters other than a-z and 0-9 as
// one space, trimmed: "¿Mamá?" → "mama".
func fold(s string) string {
	var b strings.Builder
	space := false
	for _, r := range plain(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
			continue
		}
		space = true
	}
	return b.String()
}

// dropLeading removes the given words from the start of a folded string.
func dropLeading(s string, words ...string) string {
	for {
		changed := false
		for _, w := range words {
			if rest, ok := strings.CutPrefix(s, w+" "); ok {
				s, changed = rest, true
			}
		}
		if !changed {
			return s
		}
	}
}

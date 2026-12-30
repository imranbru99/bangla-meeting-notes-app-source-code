// Package extract finds tasks, decisions and open questions in meeting notes that are
// written in Bangla, English or a mix of both. It works with rules and needs no model.
package extract

import (
	"strings"
	"unicode"
)

// forms brings the different ways to write the same Bangla letter to one form.
// Keyboards produce য়, ড় and ঢ় as one or two characters, and ো and ৌ as one or two vowel signs.
var forms = strings.NewReplacer(
	"\u09df", "\u09af\u09bc", "\u09dc", "\u09a1\u09bc", "\u09dd", "\u09a2\u09bc",
	"\u09c7\u09be", "\u09cb", "\u09c7\u09d7", "\u09cc", "\u0985\u09be", "\u0986",
	"\u200c", "", "\u200d", "", "\ufeff", "", "\u00ad", "",
	"০", "0", "১", "1", "২", "2", "৩", "3", "৪", "4", "৫", "5", "৬", "6", "৭", "7", "৮", "8", "৯", "9",
	"\u2019", "'", "\u2018", "'", "\u00a0", " ",
)

// Normal returns text in the form used for search and for the rules: one spelling per
// letter, Western digits, lower case.
func Normal(s string) string {
	s = forms.Replace(s)
	return strings.ToLower(s)
}

// isWord reports whether r belongs to a word. Bangla vowel signs are marks.
func isWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r)
}

// flat turns text into words that are separated by one space, with a space at both ends.
// Signs inside of dates and times survive.
func flat(s string) string {
	rs := []rune(Normal(s))
	var b strings.Builder
	b.WriteByte(' ')
	space := true
	for i, r := range rs {
		keep := isWord(r)
		if !keep && strings.ContainsRune("/-.:", r) && i > 0 && i+1 < len(rs) && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[i+1]) {
			keep = true
		}
		if r == '\'' && i > 0 && i+1 < len(rs) && unicode.IsLetter(rs[i-1]) && unicode.IsLetter(rs[i+1]) {
			keep = true
		}
		if keep {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	if !space {
		b.WriteByte(' ')
	}
	return b.String()
}

// Words splits text into normalised words, for search.
func Words(s string) []string { return strings.Fields(flat(s)) }

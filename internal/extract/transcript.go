package extract

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Said is one line of an imported text.
type Said struct {
	Speaker, Text string
	At            string // time in the recording, 00:12:05
}

var (
	cueRe   = regexp.MustCompile(`^\s*(?:(\d{1,2}):)?(\d{1,2}):(\d{2})[.,]\d{1,3}\s*-->`)
	voiceRe = regexp.MustCompile(`<v(?:\.[^ >]*)?\s+([^>]+)>`)
	tagRe   = regexp.MustCompile(`<[^>]*>|\{\\[^}]*\}`)
	countRe = regexp.MustCompile(`^\s*\d+\s*$`)
)

// ErrEncoding tells that a file is not Unicode text.
var ErrEncoding = errors.New("not unicode text")

// Decode reads UTF-8 or UTF-16 text.
func Decode(b []byte) (string, error) {
	if len(b) > 1 && (b[0] == 0xff && b[1] == 0xfe || b[0] == 0xfe && b[1] == 0xff) {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			if b[0] == 0xff {
				u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
			} else {
				u = append(u, uint16(b[i+1])|uint16(b[i])<<8)
			}
		}
		return string(utf16.Decode(u)), nil
	}
	s := strings.TrimPrefix(string(b), "\ufeff")
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return "", ErrEncoding
	}
	return s, nil
}

// Transcript reads plain text, WebVTT or SubRip. Cues of one speaker are joined to
// sentences and repeated captions are dropped.
func Transcript(text string) []Said {
	ls := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	cues := false
	for _, l := range ls {
		if cueRe.MatchString(l) {
			cues = true
			break
		}
	}
	out := []Said{}
	if !cues {
		for _, l := range ls {
			if l = strings.TrimSpace(l); l != "" {
				for _, p := range sentences(l, 220) {
					out = append(out, Said{Text: p})
				}
			}
		}
		return out
	}
	at, skip, last := "", true, ""
	for i, l := range ls {
		if m := cueRe.FindStringSubmatch(l); m != nil {
			at, skip = pad(m[1])+":"+pad(m[2])+":"+m[3], false
			continue
		}
		if strings.TrimSpace(l) == "" {
			skip = true // what follows is a cue number, a note or the next cue
			continue
		}
		if skip || countRe.MatchString(l) && i+1 < len(ls) && cueRe.MatchString(ls[i+1]) {
			continue
		}
		speaker := ""
		if m := voiceRe.FindStringSubmatch(l); m != nil {
			speaker = strings.TrimSpace(m[1])
		}
		l = strings.Join(strings.Fields(tagRe.ReplaceAllString(l, "")), " ")
		if l == "" || l == last {
			continue
		}
		last = l
		if n := len(out); n > 0 && (speaker == "" || speaker == out[n-1].Speaker) && !ended(out[n-1].Text) && !speakerRe.MatchString(l) && len(out[n-1].Text) < 600 {
			out[n-1].Text += " " + l
			continue
		}
		if n := len(out); speaker == "" && n > 0 && !speakerRe.MatchString(l) {
			speaker = out[n-1].Speaker
		}
		out = append(out, Said{Speaker: speaker, Text: l, At: at})
	}
	split := []Said{}
	for _, s := range out {
		for _, p := range sentences(s.Text, 160) {
			split = append(split, Said{Speaker: s.Speaker, Text: p, At: s.At})
		}
	}
	return split
}

func pad(s string) string {
	switch len(s) {
	case 0:
		return "00"
	case 1:
		return "0" + s
	}
	return s
}

func ended(s string) bool {
	return strings.HasSuffix(s, ".") || strings.HasSuffix(s, "।") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!")
}

// sentences splits text that is longer than limit characters at the end of its sentences.
func sentences(s string, limit int) []string {
	if utf8.RuneCountInString(s) <= limit {
		return []string{s}
	}
	out, b, rs := []string{}, strings.Builder{}, []rune(s)
	for i, r := range rs {
		b.WriteRune(r)
		if (r == '।' || r == '?' || r == '!' || r == '.') && (i+1 == len(rs) || rs[i+1] == ' ') && utf8.RuneCountInString(b.String()) > 12 {
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
		}
	}
	if t := strings.TrimSpace(b.String()); t != "" {
		out = append(out, t)
	}
	return out
}

// Sentences splits continuous text, such as the answer of a speech service.
func Sentences(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, sentences(l, 0)...)
		}
	}
	return out
}

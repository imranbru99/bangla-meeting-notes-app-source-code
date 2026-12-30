package platform

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Langs are the languages of the interface. The first one is the language of the source text.
var Langs = []string{"en", "bn"}

// Zone is the time zone in which days and times are shown and worked out.
var Zone = time.UTC

// Dict translates the English source text of the interface. The keys are the English sentences,
// so English needs no file. A %s in a key is replaced by an argument.
type Dict struct {
	words    map[string]string
	patterns []pattern
}

type pattern struct {
	re  *regexp.Regexp
	out string
	n   int
}

// ParseDict reads a dictionary file: a JSON object from English to the other language.
func ParseDict(b []byte) (*Dict, error) {
	d := &Dict{}
	if err := json.Unmarshal(b, &d.words); err != nil {
		return nil, err
	}
	for k, v := range d.words {
		if strings.Contains(k, "%s") {
			d.patterns = append(d.patterns, pattern{regexp.MustCompile("(?s)^" + strings.ReplaceAll(regexp.QuoteMeta(k), "%s", "(.+?)") + "$"), v, len(k) - 2*strings.Count(k, "%s")})
		}
	}
	slices.SortFunc(d.patterns, func(a, b pattern) int {
		if a.n != b.n {
			return b.n - a.n
		}
		return strings.Compare(a.out, b.out)
	})
	return d, nil
}

// Keys lists the English source texts.
func (d *Dict) Keys() map[string]string { return d.words }

// T translates a source text and fills in the arguments.
func (d *Dict) T(lang, key string, args ...any) string {
	out, known := key, false
	if lang != "en" && d != nil {
		if v, ok := d.words[key]; ok {
			out, known = v, true
		}
	}
	if len(args) > 0 {
		if !strings.Contains(out, "%") {
			return out // "1 person" already names its number
		}
		in := make([]any, len(args))
		for i, a := range args {
			in[i] = Digits(lang, a)
		}
		return fmt.Sprintf(out, in...)
	}
	if known || lang == "en" || d == nil {
		return out
	}
	// a stored or composed sentence, for example "Your plan includes 5 seats."
	for _, p := range d.patterns {
		if m := p.re.FindStringSubmatch(key); m != nil {
			in := make([]any, len(m)-1)
			for i, s := range m[1:] {
				if v, ok := d.words[s]; ok {
					in[i] = v
				} else if onlyNumber.MatchString(s) {
					in[i] = Digits(lang, s)
				} else {
					in[i] = s
				}
			}
			return fmt.Sprintf(p.out, in...)
		}
	}
	return key
}

var onlyNumber = regexp.MustCompile(`^[\d.,:/ -]+$`)

func (a *App) loadDict() error {
	b, err := fs.ReadFile(a.web, "i18n/bn.json")
	if err != nil {
		a.Dict = nil // English only
		return nil
	}
	a.Dict, err = ParseDict(b)
	return err
}

// T translates a text into the language of this request.
func (c *Ctx) T(key string, args ...any) string { return c.App.Dict.T(c.Lang(), key, args...) }

// Lang is the language of this request: the profile of a signed-in person, then the choice of the
// visitor, then the language of the browser.
func (c *Ctx) Lang() string {
	if c.lang == "" {
		c.lang = "en"
		if v := c.R.URL.Query().Get("lang"); slices.Contains(Langs, v) {
			c.lang = v
		} else if v := c.User.S("lang"); slices.Contains(Langs, v) {
			c.lang = v
		} else if ck, err := c.R.Cookie("lang"); err == nil && slices.Contains(Langs, ck.Value) {
			c.lang = ck.Value
		} else if err != nil && strings.HasPrefix(strings.ToLower(c.R.Header.Get("Accept-Language")), "bn") {
			c.lang = "bn"
		}
	}
	return c.lang
}

// LangOf is the language in which a person reads messages.
func (a *App) LangOf(user int64) string {
	if r, _ := a.DB.One("SELECT lang FROM users WHERE id=?", user); slices.Contains(Langs, r.S("lang")) {
		return r.S("lang")
	}
	return "en"
}

func (c *Ctx) keepLang(l string) {
	http.SetCookie(c.W, &http.Cookie{Name: "lang", Value: l, Path: "/", MaxAge: 365 * 86400, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func (a *App) langRoutes() {
	a.Public("POST /lang", func(c *Ctx) error {
		l, back := c.F("lang"), c.F("back")
		if !slices.Contains(Langs, l) {
			return UserError("Choose a language.")
		}
		if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") || strings.Contains(back, `\`) {
			back = "/"
		}
		c.keepLang(l)
		if c.User != nil {
			if _, err := a.DB.Run("UPDATE users SET lang=? WHERE id=?", l, c.UID()); err != nil {
				return err
			}
		}
		return c.Go(back, "")
	})
}

var bnDigits = strings.NewReplacer("0", "০", "1", "১", "2", "২", "3", "৩", "4", "৪", "5", "৫", "6", "৬", "7", "৭", "8", "৮", "9", "৯")

// Digits writes a value with the digits of the language.
func Digits(lang string, v any) string {
	s, isText := v.(string)
	if !isText {
		s = fmt.Sprint(v)
	}
	if lang != "bn" || isText && !onlyNumber.MatchString(s) {
		return s // names and other text stay as they were written
	}
	return bnDigits.Replace(s)
}

// AllDigits turns every digit of a text into the digits of the language.
func AllDigits(lang, s string) string {
	if lang == "bn" {
		return bnDigits.Replace(s)
	}
	return s
}

var (
	bnMonths = []string{"জানুয়ারি", "ফেব্রুয়ারি", "মার্চ", "এপ্রিল", "মে", "জুন", "জুলাই", "আগস্ট", "সেপ্টেম্বর", "অক্টোবর", "নভেম্বর", "ডিসেম্বর"}
	bnDays   = []string{"রবিবার", "সোমবার", "মঙ্গলবার", "বুধবার", "বৃহস্পতিবার", "শুক্রবার", "শনিবার"}
	bnShort  = []string{"রবি", "সোম", "মঙ্গল", "বুধ", "বৃহঃ", "শুক্র", "শনি"}
)

// FormatTime writes a time. The styles are day, long, month, weekday, clock and full.
func FormatTime(lang string, t time.Time, style string) string {
	bn := lang == "bn"
	switch style {
	case "day":
		if bn {
			return bnDigits.Replace(fmt.Sprintf("%s, %d %s", bnShort[t.Weekday()], t.Day(), bnMonths[t.Month()-1]))
		}
		return t.Format("Mon 2 Jan")
	case "long":
		if bn {
			return bnDigits.Replace(fmt.Sprintf("%s, %d %s %d", bnDays[t.Weekday()], t.Day(), bnMonths[t.Month()-1], t.Year()))
		}
		return t.Format("Monday, 2 January 2006")
	case "date":
		if bn {
			return bnDigits.Replace(fmt.Sprintf("%d %s %d", t.Day(), bnMonths[t.Month()-1], t.Year()))
		}
		return t.Format("2 Jan 2006")
	case "month":
		if bn {
			return bnMonths[t.Month()-1]
		}
		return t.Format("Jan")
	case "weekday":
		if bn {
			return bnDays[t.Weekday()]
		}
		return t.Format("Monday")
	case "clock":
		if bn {
			part := "রাত"
			switch h := t.Hour(); {
			case h >= 4 && h < 6:
				part = "ভোর"
			case h >= 6 && h < 12:
				part = "সকাল"
			case h >= 12 && h < 15:
				part = "দুপুর"
			case h >= 15 && h < 18:
				part = "বিকাল"
			case h >= 18 && h < 20:
				part = "সন্ধ্যা"
			}
			return part + " " + bnDigits.Replace(t.Format("3:04"))
		}
		return t.Format("3:04 pm")
	}
	return FormatTime(lang, t, "date") + ", " + FormatTime(lang, t, "clock")
}

// stampIn writes a unix time in the language and the time zone of the installation.
func stampIn(lang string, n any, style string) string {
	v := Row{"n": n}.I("n")
	if v == 0 {
		return "–"
	}
	return FormatTime(lang, time.Unix(v, 0).In(Zone), style)
}

// DayText writes a stored day (2006-01-02).
func DayText(lang, day, style string) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return FormatTime(lang, t, style)
}

func (d *Dict) ago(lang string, n any) string {
	v := Row{"n": n}.I("n")
	if v == 0 {
		return d.T(lang, "never")
	}
	x := time.Since(time.Unix(v, 0))
	past := x >= 0
	x = x.Abs()
	pick := func(n int, before, after string) string {
		if past {
			return d.T(lang, before, n)
		}
		return d.T(lang, after, n)
	}
	switch {
	case x < time.Minute:
		return d.T(lang, "just now")
	case x < time.Hour:
		return pick(int(x.Minutes()), "%s min ago", "in %s min")
	case x < 24*time.Hour:
		return pick(int(x.Hours()), "%s h ago", "in %s h")
	case x < 60*24*time.Hour:
		return pick(int(x.Hours()/24), "%s d ago", "in %s d")
	}
	return stampIn(lang, v, "date")
}

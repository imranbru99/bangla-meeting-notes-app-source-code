package extract

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

const dayForm = "2006-01-02"

// The working week in Bangladesh starts on Sunday and ends on Thursday.
const lastWorkday = time.Thursday

var weekdays = map[time.Weekday][]string{
	time.Sunday:    {"রবিবার", "রোববার", "রবি বার", "sunday", "robibar", "rabibar", "sun"},
	time.Monday:    {"সোমবার", "সোম বার", "monday", "shombar", "sombar", "mon"},
	time.Tuesday:   {"মঙ্গলবার", "মঙ্গল বার", "tuesday", "mongolbar", "mangalbar", "tues", "tue"},
	time.Wednesday: {"বুধবার", "বুধ বার", "wednesday", "budhbar", "wed"},
	time.Thursday:  {"বৃহস্পতিবার", "বৃহস্পতি বার", "বৃহষ্পতিবার", "বিষ্যুদবার", "thursday", "brihospotibar", "brihoshpotibar", "thurs", "thu"},
	time.Friday:    {"শুক্রবার", "শুক্র বার", "friday", "shukrobar", "sukrobar", "fri"},
	time.Saturday:  {"শনিবার", "শনি বার", "saturday", "shonibar", "sonibar"},
}

var months = [][]string{
	{"জানুয়ারি", "জানুয়ারী", "january", "jan"}, {"ফেব্রুয়ারি", "ফেব্রুয়ারী", "february", "feb"}, {"মার্চ", "march", "mar"}, {"এপ্রিল", "april", "apr"},
	{"মে", "may"}, {"জুন", "june", "jun"}, {"জুলাই", "july", "jul"}, {"আগস্ট", "অগাস্ট", "আগষ্ট", "august", "aug"},
	{"সেপ্টেম্বর", "september", "sept", "sep"}, {"অক্টোবর", "october", "oct"}, {"নভেম্বর", "november", "nov"}, {"ডিসেম্বর", "december", "dec"},
}

var numbers = map[string]int{
	"এক": 1, "দুই": 2, "তিন": 3, "চার": 4, "পাঁচ": 5, "ছয়": 6, "সাত": 7, "আট": 8, "দশ": 10, "পনেরো": 15,
	"one": 1, "a": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "ten": 10,
	"ek": 1, "dui": 2, "tin": 3, "char": 4, "pach": 5,
}

// tail allows the endings that Bangla joins to a word: রবিবারের, রবিবারে, কালকের.
const tail = `(?:'?(?:এর|ের|র|ে|েই|ই|ও|তে|er|e|s|r))?`

var (
	dayWord   = map[string]time.Weekday{}
	monthWord = map[string]time.Month{}
	numWord   = map[string]int{}

	isoRe, slashRe, dayMonthRe, monthDayRe, dayOnlyRe, ordinalRe *regexp.Regexp
	todayRe, tomorrowRe, afterRe, weekdayRe, spanRe              *regexp.Regexp
	thisWeekRe, nextWeekRe, monthEndRe, nextMonthRe              *regexp.Regexp
)

func init() {
	var days, mons, nums []string
	for d, ws := range weekdays {
		for _, w := range ws {
			w = Normal(w)
			dayWord[w] = d
			days = append(days, w)
		}
	}
	for i, ws := range months {
		for _, w := range ws {
			w = Normal(w)
			monthWord[w] = time.Month(i + 1)
			mons = append(mons, w)
		}
	}
	for w, n := range numbers {
		numWord[Normal(w)] = n
		nums = append(nums, Normal(w))
	}
	d, m, n := `(`+longest(days)+`)`, `(`+longest(mons)+`)`, `(\d{1,2}|`+longest(nums)+`)`
	re := func(s string) *regexp.Regexp { return regexp.MustCompile(Normal(s)) }
	isoRe = re(` (\d{4})-(\d{1,2})-(\d{1,2})` + tail + ` `)
	slashRe = re(` (\d{1,2})[/.-](\d{1,2})(?:[/.-](\d{2,4}))?` + tail + ` `)
	dayMonthRe = re(` (\d{1,2})(?: ?(?:ই|লা|রা|ঠা|শে|st|nd|rd|th|of))* ` + m + tail + ` (?:(\d{4})` + tail + ` )?`)
	monthDayRe = re(` ` + m + ` (\d{1,2})(?:st|nd|rd|th)?` + tail + ` (?:(\d{4}) )?`)
	dayOnlyRe = re(` (?:(আগামী|পরের|সামনের|agami|porer|next) (?:মাসের|masher|maser|month) )?(\d{1,2}) ?(?:ই |ই|লা |রা |ঠা |শে )?(?:তারিখ|tarikh)[^ ]* `)
	ordinalRe = re(` (?:by|before|on) (?:the )?(\d{1,2})(?:st|nd|rd|th) `)
	todayRe = re(` (?:আজ|আজকে|আজকের|আজই|আজকেই|today|tonight|eod|aaj|ajke|ajker)` + tail + ` `)
	tomorrowRe = re(` (?:আগামীকাল|আগামী কাল|কাল|কালকে|কালকের|কালকেই|কালই|tomorrow|tmrw|tomorrows|kal|kalke|kalker|agamikal|agami kal)` + tail + ` `)
	afterRe = re(` (?:পরশু|আগামী পরশু|day after tomorrow|porshu|porsu)` + tail + ` `)
	weekdayRe = re(` (?:(আগামী সপ্তাহের|পরের সপ্তাহের|সামনের সপ্তাহের|next week|porer soptaher|agami soptaher|next|আগামী|পরের|সামনের|এই|this|coming|agami|ei|গত|last|goto) )?` + d + tail + ` `)
	spanRe = re(` (?:(?:in|within|agami|আগামী) )?` + n + ` ?(দিন|সপ্তাহ|মাস|days?|weeks?|months?|din|soptaho?|mash)(?:ের|র|er)? ?(মধ্যে|ভেতর|ভিতর|পরে?|moddhe|modhe|por|time)? `)
	thisWeekRe = re(` (?:এই সপ্তাহের? (?:মধ্যে|ভেতর|শেষে)|এই সপ্তাহে|সপ্তাহের শেষে|(?:by |within |before )?(?:the )?end of (?:the |this )?week|this week|eow|ei soptah[^ ]* moddhe|ei soptahe) `)
	nextWeekRe = re(` (?:(?:আগামী|পরের|সামনের) সপ্তাহে(?:র মধ্যে|র ভেতর)?|(?:by )?next week|(?:agami|porer) soptah[^ ]*(?: moddhe)?) `)
	monthEndRe = re(` (?:(?:এই )?মাসের (?:শেষের (?:মধ্যে|দিকে|আগে)|শেষ দিকে|শেষে|মধ্যে|শেষ)|এই মাসে|(?:by )?(?:the )?end of (?:the |this )?month|this month|eom|ei masher moddhe|masher sheshe) `)
	nextMonthRe = re(` (?:(?:আগামী|পরের|সামনের) মাসে(?:র মধ্যে|র ভেতর)?|(?:by )?next month|(?:agami|porer) mash[^ ]*) `)
}

// longest joins words so that a longer word is tried before its own beginning.
func longest(ws []string) string {
	for i := range ws {
		for j := i + 1; j < len(ws); j++ {
			if len(ws[j]) > len(ws[i]) || len(ws[j]) == len(ws[i]) && ws[j] < ws[i] {
				ws[i], ws[j] = ws[j], ws[i]
			}
		}
	}
	return strings.Join(ws, "|")
}

func num(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return numWord[s]
}

// valid builds a day and refuses days that do not exist, such as 31 February.
func valid(y int, m time.Month, d int) (time.Time, bool) {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return t, d > 0 && t.Month() == m && t.Day() == d
}

func year(s string) int {
	y := num(s)
	if y > 0 && y < 100 {
		y += 2000
	}
	return y
}

// yearless finds the next such day. A day of the last two months is taken as past, not as next year.
func yearless(ref time.Time, m time.Month, d int) (time.Time, bool) {
	for y := ref.Year(); y < ref.Year()+5; y++ {
		if t, ok := valid(y, m, d); ok && !t.Before(ref) {
			if t.After(ref.AddDate(0, 10, 0)) {
				return t, false
			}
			return t, true
		}
	}
	return time.Time{}, false
}

// Due finds the day until which something has to be done, seen from the day of the meeting.
// It returns the day and the words that name it, or empty strings.
func Due(text string, meeting time.Time) (day, words string) {
	ref := time.Date(meeting.Year(), meeting.Month(), meeting.Day(), 0, 0, 0, 0, time.UTC)
	s := flat(text)
	give := func(t time.Time, m string) (string, string) { return t.Format(dayForm), strings.TrimSpace(m) }
	if m := isoRe.FindStringSubmatch(s); m != nil {
		if t, ok := valid(num(m[1]), time.Month(num(m[2])), num(m[3])); ok {
			return give(t, m[0])
		}
	}
	for _, x := range []struct {
		re      *regexp.Regexp
		d, m, y int
	}{{dayMonthRe, 1, 2, 3}, {monthDayRe, 2, 1, 3}, {slashRe, 1, 2, 3}} {
		m := x.re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		mon := monthWord[m[x.m]]
		if mon == 0 {
			mon = time.Month(num(m[x.m]))
		}
		if mon < 1 || mon > 12 {
			continue
		}
		if x.re == slashRe && m[3] == "" && !strings.Contains(m[0], "/") {
			continue // 2.5 and 10-12 are amounts, not days
		}
		if m[x.y] != "" {
			if t, ok := valid(year(m[x.y]), mon, num(m[x.d])); ok && !t.Before(ref) {
				return give(t, m[0])
			}
			continue
		}
		if t, ok := yearless(ref, mon, num(m[x.d])); ok {
			return give(t, m[0])
		}
	}
	if m := dayOnlyRe.FindStringSubmatch(s); m != nil {
		if t, ok := monthDay(ref, num(m[2]), m[1] != ""); ok {
			return give(t, m[0])
		}
	}
	if m := ordinalRe.FindStringSubmatch(s); m != nil {
		if t, ok := monthDay(ref, num(m[1]), false); ok {
			return give(t, m[0])
		}
	}
	if m := afterRe.FindString(s); m != "" && !strings.Contains(s, Normal(" গত পরশু")) {
		return give(ref.AddDate(0, 0, 2), m)
	}
	for _, m := range weekdayRe.FindAllStringSubmatch(s, -1) {
		if t, ok := weekday(ref, dayWord[m[2]], m[1]); ok {
			return give(t, m[0])
		}
	}
	if m := tomorrowRe.FindString(s); m != "" {
		return give(ref.AddDate(0, 0, 1), m)
	}
	if m := todayRe.FindString(s); m != "" {
		return give(ref, m)
	}
	if m := spanRe.FindStringSubmatch(s); m != nil && (m[3] != "" || strings.HasPrefix(m[0], " in ") || strings.HasPrefix(m[0], " within ")) {
		n, unit := num(m[1]), m[2]
		switch {
		case strings.HasPrefix(unit, Normal("দিন")), strings.HasPrefix(unit, "d"):
			return give(ref.AddDate(0, 0, n), m[0])
		case strings.HasPrefix(unit, Normal("সপ্তাহ")), strings.HasPrefix(unit, "w"), strings.HasPrefix(unit, "s"):
			return give(ref.AddDate(0, 0, 7*n), m[0])
		}
		return give(addMonths(ref, n), m[0])
	}
	start := ref.AddDate(0, 0, -int(ref.Weekday()))
	if m := nextWeekRe.FindString(s); m != "" {
		return give(start.AddDate(0, 0, 7+int(lastWorkday)), m)
	}
	if m := thisWeekRe.FindString(s); m != "" {
		if ref.Weekday() > lastWorkday {
			start = start.AddDate(0, 0, 7) // on a weekend the coming week is meant
		}
		return give(start.AddDate(0, 0, int(lastWorkday)), m)
	}
	first := time.Date(ref.Year(), ref.Month(), 1, 0, 0, 0, 0, time.UTC)
	if m := nextMonthRe.FindString(s); m != "" {
		return give(first.AddDate(0, 2, -1), m)
	}
	if m := monthEndRe.FindString(s); m != "" {
		return give(first.AddDate(0, 1, -1), m)
	}
	return "", ""
}

// monthDay finds the next month that has this day.
func monthDay(ref time.Time, d int, next bool) (time.Time, bool) {
	if d < 1 || d > 31 {
		return time.Time{}, false
	}
	first := time.Date(ref.Year(), ref.Month(), 1, 0, 0, 0, 0, time.UTC)
	if next {
		first = first.AddDate(0, 1, 0)
		return valid(first.Year(), first.Month(), d)
	}
	for i := range 4 {
		m := first.AddDate(0, i, 0)
		if t, ok := valid(m.Year(), m.Month(), d); ok && !t.Before(ref) {
			return t, true
		}
	}
	return time.Time{}, false
}

// addMonths keeps the day, or takes the last day of a shorter month.
func addMonths(t time.Time, n int) time.Time {
	m := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	last := m.AddDate(0, 1, -1).Day()
	return m.AddDate(0, 0, min(t.Day(), last)-1)
}

// weekday finds a day by its name. "আগামী রবিবার" and "by Friday" mean the coming one,
// "next Monday" and "আগামী সপ্তাহের সোমবার" the one in the next week, which starts on Sunday.
func weekday(ref time.Time, d time.Weekday, before string) (time.Time, bool) {
	switch before {
	case Normal("গত"), "last", "goto":
		return time.Time{}, false
	case "next", "next week", "porer soptaher", "agami soptaher", Normal("আগামী সপ্তাহের"), Normal("পরের সপ্তাহের"), Normal("সামনের সপ্তাহের"):
		return ref.AddDate(0, 0, 7-int(ref.Weekday())+int(d)), true
	}
	n := (int(d) - int(ref.Weekday()) + 7) % 7
	if n == 0 {
		n = 7
	}
	return ref.AddDate(0, 0, n), true
}

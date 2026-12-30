package extract

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Kinds of findings. They are also the marks of a line in the notes.
const (
	Action   = "action"
	Decision = "decision"
	Question = "question"
)

// Person is somebody who can own a task. Names holds the full name and every other name,
// in any script: "Rina Akter", "রিনা", "রিনা আপা".
type Person struct {
	ID    int64
	Names []string
}

// Item is one finding. Nothing is added to a meeting before a person confirms it.
type Item struct {
	Kind, Title string
	Owner       int64  // 0 when nobody was recognised
	Due         string // 2006-01-02, or empty
	DueWords    string // the words that name the day
	Why         string // the word or rule that led to the finding
}

// Line is one line of the notes with the person who said it, when that is known.
type Line struct {
	Text    string
	Speaker string // name before a colon, as in "Rina: I will call"
	Author  int64  // who typed the line; 0 for imported text
}

var (
	prefixRe = regexp.MustCompile(`(?i)^\s*(?:[-*•–]\s*)?(?:\[[ x]?\]\s*)?(action items?|action|to-?do|task|decisions?|decided|question|open question|open|প্রশ্ন|সিদ্ধান্ত|কাজ|করণীয়|করণীয়|দায়িত্ব|দায়িত্ব)\s*(?:\(([^)]{2,40})\)|@?)\s*[:：\-–]\s*`)
	prefixes = map[string]string{"action": Action, "todo": Action, "to-do": Action, "task": Action, "কাজ": Action, "করণীয়": Action, "দায়িত্ব": Action,
		"decision": Decision, "decided": Decision, "সিদ্ধান্ত": Decision, "question": Question, "open question": Question, "open": Question, "প্রশ্ন": Question}
	speakerRe = regexp.MustCompile(`^\s*([\p{L}\p{M}][\p{L}\p{M}. ]{1,38}?)\s*[:：]\s+(\S.*)$`)

	undecided = phrases("সিদ্ধান্ত হয়নি", "সিদ্ধান্ত হয় নি", "সিদ্ধান্ত নেওয়া হয়নি", "সিদ্ধান্ত নেয়া হয়নি", "ঠিক হয়নি", "ঠিক হয় নি", "চূড়ান্ত হয়নি", "ঠিক করা হয়নি",
		"not decided", "undecided", "no decision", "not agreed", "not final", "tbd", "to be confirmed", "to be decided", "still open", "unclear", "জানা যায়নি", "final hoyni", "final hoy nai", "thik hoyni")
	decided = phrases("সিদ্ধান্ত হলো", "সিদ্ধান্ত হল", "সিদ্ধান্ত হয়েছে", "সিদ্ধান্ত নেওয়া হলো", "সিদ্ধান্ত নেওয়া হয়েছে", "সিদ্ধান্ত নেয়া হয়েছে", "সিদ্ধান্ত নিলাম", "ঠিক হলো", "ঠিক হল", "ঠিক হয়েছে", "ঠিক করা হলো", "ঠিক করা হয়েছে",
		"চূড়ান্ত হলো", "চূড়ান্ত হয়েছে", "চূড়ান্ত করা হলো", "চূড়ান্ত করা হয়েছে", "অনুমোদন দেওয়া হলো", "অনুমোদন দেওয়া হয়েছে", "অনুমোদিত", "একমত হলাম", "সবাই একমত", "সবাই রাজি",
		"decided", "we agreed", "it was agreed", "agreed to", "agreed that", "all agreed", "approved", "resolved to", "we will go with", "we'll go with", "going with", "final decision", "finalized", "finalised",
		"final holo", "final hoyeche", "thik holo", "thik hoyeche", "decision holo", "shiddhanto holo", "ফাইনাল হলো", "ফাইনাল হয়েছে", "ফাইনাল করা হলো")
	// strong words make a line a task by themselves
	strong = phrases("করতে হবে", "দিতে হবে", "নিতে হবে", "পাঠাতে হবে", "জানাতে হবে", "আনতে হবে", "দেখতে হবে", "করা লাগবে", "দিতে হবে", "করা দরকার", "করতে হইবে", "দায়িত্ব নেবে", "দায়িত্ব নিলেন", "দায়িত্ব নিল", "দায়িত্বে থাকবে", "দায়িত্বে থাকবেন",
		"need to", "needs to", "has to", "have to", "must", "will follow up", "action", "please", "korte hobe", "dite hobe", "nite hobe", "pathate hobe", "kora lagbe", "janate hobe")
	// weak words need a person or a day next to them
	weak    = phrases("will", "to", "should", "shall", "'ll", "i'll", "we'll", "he'll", "she'll", "going to", "can you", "could you", "করুন", "দিন", "পাঠান", "জানান", "করবা", "দিবা", "লাগবে", "দরকার", "hobe", "lagbe", "koro", "daw", "den")
	noTask  = phrases("will be", "will not", "won't", "should not", "shouldn't", "do not", "don't", "করবে না", "করবেন না", "করব না", "দেবে না", "দেবেন না", "লাগবে না", "করতে হবে না", "দরকার নেই", "দরকার নাই", "korbe na", "lagbe na", "need not", "no need to", "did not", "has been", "have been")
	stateOK = phrases("will be responsible", "will be sent by", "will be done by", "will be ready by")
	firstMe = phrases("i will", "i'll", "i need to", "i have to", "i can", "i shall", "আমি", "ami", "আমার", "let me")

	// future verbs: করবে, পাঠাবেন, দেখবো. -ব alone also ends nouns such as হিসাব, so those verbs are listed.
	futureRe = regexp.MustCompile(`^[\p{L}\p{M}]{2,}(বে|বেন|বো|be|ben|bo)$`)
	futureB  = words("করব", "দেব", "দিব", "নেব", "নিব", "পাঠাব", "জানাব", "দেখব", "বলব", "লিখব", "আনব", "রাখব", "বানাব", "কিনব", "যাব", "শেষ করব", "korb", "krbo", "dibo", "pathabo", "janabo")
	notVerb  = words("তবে", "হবে", "হবেন", "কবে", "তাহলে", "কিভাবে", "কীভাবে", "এভাবে", "সেভাবে", "যেভাবে", "ভাবে", "ভালোভাবে", "সঠিকভাবে", "যাবে", "যাবেন", "থাকবে", "থাকবেন", "পারবে", "পারবেন", "আসবে", "লাগবে", "বাড়বে", "কমবে", "চলবে",
		"maybe", "be", "describe", "subscribe", "tribe", "globe", "cube", "tube", "vibe", "probe", "hobe", "tobe", "kobe", "jabe", "kivabe", "kibhabe", "evabe", "thakbe", "parbe", "lagbe", "barbe", "asbe", "bishoy", "jumbo", "combo", "turbo", "october", "limbo", "garbo", "adobe", "wardrobe", "microbe", "youtube", "unsubscribe")
)

func phrases(ps ...string) []string {
	for i, p := range ps {
		ps[i] = strings.TrimSpace(flat(p))
	}
	return ps
}

func words(ws ...string) map[string]bool {
	m := map[string]bool{}
	for _, w := range ws {
		m[Normal(w)] = true
	}
	return m
}

// find returns the first phrase that stands in s as whole words.
func find(s string, ps []string) string {
	for _, p := range ps {
		if strings.Contains(s, " "+p+" ") {
			return p
		}
	}
	return ""
}

// Speaker splits "Rina: I will call" when the part before the colon looks like a name.
func Speaker(text string, people []Person) (name, rest string) {
	m := speakerRe.FindStringSubmatch(text)
	if m == nil || prefixRe.MatchString(text) {
		return "", text
	}
	if len(strings.Fields(m[1])) > 3 {
		return "", text
	}
	if who(flat(m[1]), people, false) > 0 {
		return m[1], m[2]
	}
	return "", text
}

// Read looks at one line. A line can hold a decision and the task that follows from it.
func Read(l Line, meeting time.Time, people []Person) []Item {
	text := strings.TrimSpace(l.Text)
	if utf8.RuneCountInString(text) < 6 {
		return nil
	}
	speaker := l.Speaker
	if speaker == "" {
		speaker, text = Speaker(text, people)
	}
	kind, owner, body := "", int64(0), text
	if m := prefixRe.FindStringSubmatch(text); m != nil {
		body = strings.TrimSpace(text[len(m[0]):])
		if utf8.RuneCountInString(body) < 4 {
			return nil
		}
		p := Normal(m[1])
		if strings.HasPrefix(p, "action") {
			p = "action"
		} else if strings.HasPrefix(p, "decision") {
			p = "decision"
		}
		for k, v := range prefixes {
			if Normal(k) == p {
				kind = v
			}
		}
		if m[2] != "" {
			owner = who(flat(m[2]), people, false)
		}
	}
	s := flat(body)
	title := clean(body)
	if kind == Question {
		return []Item{{Kind: Question, Title: title, Why: "marked"}}
	}
	task := func(why string) Item {
		it := Item{Kind: Action, Title: title, Owner: owner, Why: why}
		it.Due, it.DueWords = Due(body, meeting)
		if it.Owner == 0 {
			it.Owner = who(s, people, true)
		}
		if it.Owner == 0 && find(s, firstMe) != "" {
			if it.Owner = who(flat(speaker), people, false); it.Owner == 0 && speaker == "" {
				it.Owner = l.Author
			}
		}
		return it
	}
	if kind == Action {
		return []Item{task("marked")}
	}
	if kind == "" && strings.HasSuffix(strings.TrimRight(body, " \"'”)।"), "?") {
		it := Item{Kind: Question, Title: title, Why: "?"}
		// "Rina, can you send it by Sunday?" asks for work
		if t := task("?"); t.Owner > 0 && t.Due != "" && (find(s, weak) != "" || verb(s) != "") {
			return []Item{t}
		}
		return []Item{it}
	}
	if w := find(s, undecided); w != "" && kind == "" {
		return []Item{{Kind: Question, Title: title, Why: w}}
	}
	out := []Item{}
	if kind == Decision {
		out = append(out, Item{Kind: Decision, Title: title, Why: "marked"})
	} else if w := find(s, decided); w != "" {
		out = append(out, Item{Kind: Decision, Title: title, Why: w})
	}
	if find(s, noTask) != "" && find(s, stateOK) == "" {
		return out
	}
	t := task("")
	named := t.Owner > 0
	if w := find(s, strong); w != "" && w != "please" && w != "action" && (len(out) == 0 || named) {
		t.Why = w
	} else if w := verb(s); w != "" && (named || t.Due != "") && (len(out) == 0 || named) {
		t.Why = w
	} else if w := find(s, firstMe); w != "" && t.Due != "" && len(out) == 0 && find(s, weak) != "" {
		t.Why = w
	} else if w := find(s, weak); w != "" && named && (len(out) == 0 || t.Due != "") {
		if w != "to" || ownerTo(s, people) {
			t.Why = w
		}
	} else if find(s, strong) != "" && (named || t.Due != "") {
		t.Why = find(s, strong)
	}
	if t.Why != "" {
		out = append(out, t)
	}
	return out
}

func verb(s string) string {
	for _, w := range strings.Fields(s) {
		if futureB[w] || futureRe.MatchString(w) && !notVerb[w] && !strings.HasSuffix(w, Normal("ভাবে")) {
			return w
		}
	}
	return ""
}

// ownerTo recognises the short form "Rina to send the file".
func ownerTo(s string, people []Person) bool {
	for _, p := range people {
		for _, n := range names(p) {
			if strings.HasPrefix(s, " "+strings.Join(n, " ")+" to ") {
				return true
			}
		}
	}
	return false
}

func clean(s string) string {
	s = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), "-*•–"))
	r := []rune(s)
	if len(r) > 200 {
		s = strings.TrimSpace(string(r[:200])) + "…"
	}
	return s
}

// endings are joined to a name in Bangla. The first group marks the person who gets something.
var (
	receiver = map[string]bool{"কে": true, "র": true, "ের": true, "এর": true, "ke": true, "r": true, "er": true, "'s": true}
	plain    = map[string]bool{"": true, "ই": true, "ও": true, "রা": true}
	towards  = map[string]bool{"to": true, "with": true, "for": true, "from": true, "ask": true, "tell": true, "remind": true}
)

// who finds the person who is meant. In "Rina will send it to Karim" and "রিনা করিমকে পাঠাবে"
// that is Rina. With "হবে" the person carries the ending -কে or -র: "করিমকে পাঠাতে হবে".
// A name that fits several people counts for none of them.
func who(s string, people []Person, sentence bool) int64 {
	type hit struct {
		id   int64
		at   int
		size int
		soft bool
	}
	hits := []hit{}
	ws := strings.Fields(s)
	for _, p := range people {
		best := hit{}
		for _, name := range names(p) {
			for i := 0; i+len(name) <= len(ws); i++ {
				soft, ok := false, true
				for j, n := range name {
					rest, fits := strings.CutPrefix(ws[i+j], n)
					switch {
					case !fits || j < len(name)-1 && rest != "":
						ok = false
					case receiver[rest]:
						soft = true
					case !plain[rest]:
						ok = false
					}
					if !ok {
						break
					}
				}
				if ok && i > 0 && towards[ws[i-1]] {
					soft = true
				}
				if ok && (best.id == 0 || best.soft && !soft || best.soft == soft && len(name) > best.size) {
					best = hit{p.ID, i, len(name), soft}
				}
			}
		}
		if best.id > 0 {
			hits = append(hits, best)
		}
	}
	pick := hit{}
	twice := false
	for _, h := range hits {
		switch {
		case pick.id == 0, pick.soft && !h.soft, pick.soft == h.soft && h.at < pick.at, pick.soft == h.soft && h.at == pick.at && h.size > pick.size:
			pick, twice = h, false
		case h.at == pick.at && h.size == pick.size && h.soft == pick.soft:
			twice = true
		}
	}
	if twice {
		return 0
	}
	if sentence && pick.soft && find(s, []string{Normal("হবে"), "hobe", Normal("লাগবে"), "lagbe", Normal("দায়িত্ব")}) == "" {
		return 0
	}
	return pick.id
}

// names lists the full name, the other names and the first name of a person.
func names(p Person) [][]string {
	out := [][]string{}
	for i, n := range p.Names {
		ws := strings.Fields(flat(n))
		if len(ws) == 0 {
			continue
		}
		out = append(out, ws)
		if i == 0 && len(ws) > 1 {
			for _, w := range ws[:len(ws)-1] {
				if !titles[w] && utf8.RuneCountInString(w) > 2 {
					out = append(out, []string{w}) // the first given name
					break
				}
			}
		}
	}
	return out
}

var titles = words("md", "mohammad", "mohammed", "muhammad", "mst", "mrs", "dr", "engr", "মো", "মোঃ", "মোহাম্মদ", "মোছাঃ", "ডা", "ড")

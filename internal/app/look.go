package app

import (
	"encoding/csv"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

// today fills the first page of the panel.
func (s *service) today(c *ctx) (string, Row, error) {
	db, v := s.a.DB, look(c)
	start, end := midnight(today()), midnight(addDays(today(), 1))
	d := Row{"Title": "Today", "Date": today(), "Names": s.names(c.WSID()), "Now": platform.Now()}
	var err error
	get := func(k, q string, args ...any) {
		if err == nil {
			d[k], err = db.All(q, args...)
		}
	}
	get("Meetings", "SELECT m.*,(SELECT COUNT(*) FROM attendees x WHERE x.meeting_id=m.id) AS people,(SELECT COUNT(*) FROM agenda g WHERE g.meeting_id=m.id) AS items FROM meetings m WHERE "+v.meetings()+" AND m.status<>'cancelled' AND (m.starts_at>=? AND m.starts_at<? OR m.status='live') ORDER BY m.starts_at", start, end)
	get("Coming", "SELECT m.* FROM meetings m WHERE "+v.meetings()+" AND m.status='planned' AND m.starts_at>=? ORDER BY m.starts_at LIMIT 5", end)
	get("Approve", "SELECT m.* FROM meetings m WHERE "+v.meetings()+" AND m.status='done' AND m.min_status='draft' AND m.chair_id=? ORDER BY m.starts_at DESC LIMIT 5", c.UID())
	get("Decisions", "SELECT b.id,b.text,b.meeting_id,m.title,m.starts_at FROM blocks b JOIN meetings m ON m.id=b.meeting_id WHERE b.kind='decision' AND "+v.meetings()+" ORDER BY m.starts_at DESC,b.pos LIMIT 5")
	if c.Can("editor") {
		get("Found", "SELECT m.id,m.title,COUNT(*) AS n FROM suggestions f JOIN meetings m ON m.id=f.meeting_id WHERE f.status='open' AND m.min_status='draft' AND "+v.meetings()+" GROUP BY m.id ORDER BY m.starts_at DESC LIMIT 5")
	}
	if err != nil {
		return "", nil, err
	}
	tasks, err := s.taskList(v, c.UID(), "AND t.status IN('open','doing') ORDER BY t.due='',t.due,t.id LIMIT 12")
	if err != nil {
		return "", nil, err
	}
	for _, t := range tasks {
		t["may"] = works(c, t)
	}
	d["Tasks"] = tasks
	d["Open"] = db.Int("SELECT COUNT(*) FROM tasks t WHERE t.status IN('open','doing') AND " + v.tasks())
	d["Late"] = db.Int("SELECT COUNT(*) FROM tasks t WHERE t.status IN('open','doing') AND t.due<>'' AND t.due<? AND "+v.tasks(), today())
	d["Week"] = db.Int("SELECT COUNT(*) FROM tasks t WHERE t.status='done' AND t.done_at>=? AND "+v.tasks(), midnight(sunday(today())))
	d["Empty"] = db.Int("SELECT COUNT(*) FROM meetings m WHERE "+v.meetings()) == 0
	return "dash", d, nil
}

// Hit is one result of a search.
type Hit struct {
	Kind, Text, Where, Link string
	Parts                   []Piece
	At                      int64
}

// Piece is a part of a text, marked when it matches the search.
type Piece struct {
	Text string
	Hit  bool
}

var likeSafe = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// terms splits a search into words. Each word comes with its translations from the word pairs.
func (s *service) terms(ws int64, q string) [][]string {
	ps, _ := s.a.DB.All("SELECT bangla,english FROM word_pairs WHERE workspace_id=?", ws)
	out := [][]string{}
	for _, w := range extract.Words(q) {
		if len(out) == 8 {
			break
		}
		alt := []string{w}
		for _, p := range ps {
			b, e := extract.Normal(p.S("bangla")), extract.Normal(p.S("english"))
			if b == w {
				alt = append(alt, e)
			} else if e == w {
				alt = append(alt, b)
			}
		}
		out = append(out, alt)
	}
	return out
}

func match(col string, terms [][]string) (string, []any) {
	parts, args := []string{}, []any{}
	for _, alt := range terms {
		or := []string{}
		for _, w := range alt {
			or = append(or, col+` LIKE ? ESCAPE '\'`)
			args = append(args, "%"+likeSafe.Replace(w)+"%")
		}
		parts = append(parts, "("+strings.Join(or, " OR ")+")")
	}
	return strings.Join(parts, " AND "), args
}

// search looks through meetings, notes and tasks that the person may see.
func (s *service) search(v view, q string) ([]Hit, error) {
	terms := s.terms(v.ws, q)
	if len(terms) == 0 {
		return nil, nil
	}
	out := []Hit{}
	add := func(kind, where, link, text string, at int64) {
		out = append(out, Hit{Kind: kind, Text: text, Where: where, Link: link, Parts: pieces(text, terms), At: at})
	}
	w, args := match("m.norm", terms)
	ms, err := s.a.DB.All("SELECT m.* FROM meetings m WHERE "+v.meetings()+" AND "+w+" ORDER BY m.starts_at DESC LIMIT 30", args...)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		add("meeting", m.S("goal"), href(m, ""), m.S("title"), m.I("starts_at"))
	}
	w, args = match("t.norm", terms)
	ts, err := s.a.DB.All(v.taskSelect()+" WHERE "+v.tasks()+" AND "+w+" ORDER BY t.id DESC LIMIT 50", args...)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		add("task", t.S("meeting"), fmt.Sprintf("/app/tasks/%d", t.I("id")), t.S("title"), t.I("created_at"))
	}
	w, args = match("b.norm", terms)
	bs, err := s.a.DB.All("SELECT b.id,b.kind,b.text,b.meeting_id,m.title,m.starts_at FROM blocks b JOIN meetings m ON m.id=b.meeting_id WHERE "+v.meetings()+" AND "+w+" ORDER BY m.starts_at DESC,b.pos LIMIT 100", args...)
	if err != nil {
		return nil, err
	}
	for _, b := range bs {
		add(b.S("kind"), b.S("title"), fmt.Sprintf("/app/meetings/%d/room#b%d", b.I("meeting_id"), b.I("id")), b.S("text"), b.I("starts_at"))
	}
	return out, nil
}

// pieces marks the words of a text that match, in the spelling of the text.
func pieces(text string, terms [][]string) []Piece {
	out := []Piece{}
	for i, w := range strings.SplitAfter(text, " ") {
		n, hit := extract.Normal(w), false
		for _, alt := range terms {
			hit = hit || slices.ContainsFunc(alt, func(x string) bool { return strings.Contains(n, x) })
		}
		if i > 0 && out[len(out)-1].Hit == hit {
			out[len(out)-1].Text += w
			continue
		}
		out = append(out, Piece{w, hit})
	}
	return out
}

// Person is one row of the weekly report.
type Person struct {
	ID                             int64
	Name                           string
	OnTime, DoneLate, Late, Coming int64
	Tasks                          []Row
}

// Done counts the finished tasks.
func (p Person) Done() int64 { return p.OnTime + p.DoneLate }

// week works out the report from Sunday to Saturday. A task counts as done late when it was
// finished after its due date, and as late when it was still open at the end of the week,
// or is open now in the current week.
func (s *service) week(v view, first string) ([]Person, error) {
	from, to := midnight(first), midnight(addDays(first, 7))
	edge := min(addDays(first, 7), today()) // due before this day and not done means late
	rs, err := s.a.DB.All(v.taskSelect()+" WHERE "+v.tasks()+" AND t.status<>'dropped' AND t.created_at<? AND (t.done_at=0 OR t.done_at>=?) ORDER BY t.due='',t.due,t.id", to, from)
	if err != nil {
		return nil, err
	}
	names := s.names(v.ws)
	by := map[int64]*Person{}
	for _, t := range rs {
		o := t.I("owner_id")
		if by[o] == nil {
			by[o] = &Person{ID: o, Name: names[o]}
		}
		p := by[o]
		done := t.I("done_at") > 0 && t.I("done_at") < to
		switch {
		case done && t.S("due") != "" && local(t.I("done_at")).Format(dayForm) > t.S("due"):
			p.DoneLate++
			t["result"] = "done_late"
		case done:
			p.OnTime++
			t["result"] = "on_time"
		case t.S("due") != "" && t.S("due") < edge:
			p.Late++
			t["result"] = "late"
		case t.S("due") != "" && t.S("due") < addDays(first, 7):
			p.Coming++
			t["result"] = "due"
		default:
			continue
		}
		p.Tasks = append(p.Tasks, t)
	}
	out := []Person{}
	for _, p := range by {
		if len(p.Tasks) > 0 {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].ID == 0) != (out[j].ID == 0) {
			return out[j].ID == 0
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (s *service) lookRoutes() {
	a := s.a
	a.Member("GET /app/search", "viewer", func(c *ctx) error {
		q := platform.Trunc(200, c.F("q"))
		hits, err := s.search(look(c), q)
		if err != nil {
			return err
		}
		return c.Render("search", Row{"Title": "Search", "Q": q, "Hits": hits})
	})
	a.Member("GET /app/decisions", "viewer", func(c *ctx) error {
		kind := extract.Decision
		if c.F("kind") == extract.Question {
			kind = extract.Question
		}
		where, args := "", []any{kind}
		if terms := s.terms(c.WSID(), c.F("q")); len(terms) > 0 {
			w, more := match("b.norm", terms)
			where, args = " AND "+w, append(args, more...)
		}
		rs, err := a.DB.All("SELECT b.*,m.title,m.starts_at,m.min_status,(SELECT COUNT(*) FROM tasks t WHERE t.block_id=b.id) AS tasks FROM blocks b JOIN meetings m ON m.id=b.meeting_id WHERE b.kind=? AND "+look(c).meetings()+where+" ORDER BY m.starts_at DESC,b.pos LIMIT 300", args...)
		if err != nil {
			return err
		}
		return c.Render("decisions", Row{"Title": "Decisions", "Kind": kind, "Rows": rs, "Q": c.F("q"), "Write": c.Can("editor")})
	})
	a.Member("POST /app/decisions/{id}", "editor", func(c *ctx) error {
		b, err := a.DB.One("SELECT b.* FROM blocks b JOIN meetings m ON m.id=b.meeting_id WHERE b.id=? AND b.kind IN('decision','question') AND "+look(c).meetings(), c.ID("id"))
		if err != nil {
			return err
		}
		if b == nil {
			return platform.ErrNotFound
		}
		state, answer := c.F("state"), platform.Trunc(1000, c.F("answer"))
		if !oneOf(state, "open", "changed", "answered") {
			return platform.UserError("Choose a valid status.")
		}
		if state == "answered" && answer == "" {
			return platform.UserError("Write the answer first.")
		}
		if _, err := a.DB.Run("UPDATE blocks SET state=?,answer=? WHERE id=?", state, answer, b.I("id")); err != nil {
			return err
		}
		_, _ = a.DB.Run("UPDATE meetings SET rev=rev+1 WHERE id=? AND min_status='draft'", b.I("meeting_id"))
		c.Audit(b.S("kind")+"."+state, platform.Trunc(80, b.S("text")))
		return c.Go("/app/decisions?kind="+b.S("kind"), "Saved.")
	})
	a.Member("GET /app/report", "editor", func(c *ctx) error {
		first := sunday(today())
		if d := c.F("week"); isDay(d) {
			first = sunday(d)
		}
		ps, err := s.week(look(c), first)
		if err != nil {
			return err
		}
		sum := Person{}
		for _, p := range ps {
			sum.OnTime, sum.DoneLate, sum.Late, sum.Coming = sum.OnTime+p.OnTime, sum.DoneLate+p.DoneLate, sum.Late+p.Late, sum.Coming+p.Coming
		}
		ds, err := a.DB.All("SELECT b.text,m.title,m.id,m.starts_at FROM blocks b JOIN meetings m ON m.id=b.meeting_id WHERE b.kind='decision' AND m.starts_at>=? AND m.starts_at<? AND "+look(c).meetings()+" ORDER BY m.starts_at,b.pos", midnight(first), midnight(addDays(first, 7)))
		if err != nil {
			return err
		}
		return c.Render("report", Row{"Title": "Weekly report", "People": ps, "Sum": sum, "Decisions": ds, "First": first, "Last": addDays(first, 6), "Prev": addDays(first, -7), "Next": addDays(first, 7), "More": addDays(first, 7) <= today()})
	})
	a.Member("GET /app/report/export.csv", "editor", func(c *ctx) error {
		first := sunday(today())
		if d := c.F("week"); isDay(d) {
			first = sunday(d)
		}
		ps, err := s.week(look(c), first)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
		c.W.Header().Set("Content-Disposition", `attachment; filename="week-`+first+`.csv"`)
		_, _ = c.W.Write([]byte("\ufeff"))
		w := csv.NewWriter(c.W)
		_ = w.Write([]string{"person", "done_on_time", "done_late", "still_late", "due_this_week"})
		for _, p := range ps {
			_ = w.Write([]string{safe(p.Name), fmt.Sprint(p.OnTime), fmt.Sprint(p.DoneLate), fmt.Sprint(p.Late), fmt.Sprint(p.Coming)})
		}
		w.Flush()
		return w.Error()
	})
	a.Member("GET /app/people", "editor", func(c *ctx) error {
		ps, err := s.people(c.WSID())
		if err != nil {
			return err
		}
		v := look(c)
		for _, p := range ps {
			p["open"] = a.DB.Int("SELECT COUNT(*) FROM tasks t WHERE t.owner_id=? AND t.status IN('open','doing') AND "+v.tasks(), p.I("id"))
			p["late"] = a.DB.Int("SELECT COUNT(*) FROM tasks t WHERE t.owner_id=? AND t.status IN('open','doing') AND t.due<>'' AND t.due<? AND "+v.tasks(), p.I("id"), today())
			p["may"] = c.Can("manager") || p.I("id") == c.UID()
		}
		line := c.F("try")
		d := Row{"Title": "People and names", "Rows": ps, "Try": line}
		if line != "" {
			d["Read"], d["Names"] = extract.Read(extract.Line{Text: line, Author: c.UID()}, now(), cast(ps)), s.names(c.WSID())
		}
		return c.Render("people", d)
	})
	a.Member("POST /app/people/{id}", "editor", func(c *ctx) error {
		if !c.Can("manager") && c.ID("id") != c.UID() {
			return platform.ErrForbidden
		}
		if !s.isMember(c.WSID(), c.ID("id")) {
			return platform.ErrNotFound
		}
		if _, err := a.DB.Run("INSERT INTO profiles(workspace_id,user_id,names) VALUES(?,?,?) ON CONFLICT(workspace_id,user_id) DO UPDATE SET names=excluded.names", c.WSID(), c.ID("id"), platform.Trunc(300, c.F("names"))); err != nil {
			return err
		}
		c.Audit("people.names", c.R.PathValue("id"))
		return c.Go("/app/people", "Saved.")
	})
}

// remind tells people about meetings that start soon and, once on a working morning, about their tasks.
func (s *service) remind(at time.Time) {
	db, l := s.a.DB, at.In(platform.Zone)
	first := func(user int64, key string) bool {
		n, err := db.Changed("INSERT INTO sent(user_id,key,created_at) VALUES(?,?,?) ON CONFLICT DO NOTHING", user, key, at.Unix())
		return err == nil && n == 1
	}
	soon, _ := db.All("SELECT m.id,m.title,m.starts_at,m.link,x.user_id,u.email FROM meetings m JOIN attendees x ON x.meeting_id=m.id JOIN members k ON k.workspace_id=m.workspace_id AND k.user_id=x.user_id JOIN users u ON u.id=x.user_id AND u.status='active' WHERE m.status='planned' AND x.rsvp<>'no' AND m.starts_at>? AND m.starts_at<=?", at.Unix(), at.Unix()+1800)
	for _, m := range soon {
		if first(m.I("user_id"), fmt.Sprintf("meeting:%d:%d", m.I("id"), m.I("starts_at"))) {
			s.a.Notify(m.I("user_id"), "Starts soon: "+m.S("title"), href(m, "/room"))
		}
	}
	if l.Hour() < 9 || l.Weekday() == time.Friday || l.Weekday() == time.Saturday {
		return
	}
	day := l.Format(dayForm)
	next := addDays(day, 1)
	if l.Weekday() == time.Thursday {
		next = addDays(day, 3) // the weekend is over on Sunday
	}
	rs, _ := db.All("SELECT t.title,t.due,t.owner_id,t.workspace_id,u.email FROM tasks t JOIN members k ON k.workspace_id=t.workspace_id AND k.user_id=t.owner_id JOIN users u ON u.id=t.owner_id AND u.status='active' WHERE t.status IN('open','doing') AND t.due<>'' AND t.due<=? ORDER BY t.owner_id,t.workspace_id,t.due", next)
	type key struct{ user, ws int64 }
	by, order := map[key][]Row{}, []key{}
	for _, r := range rs {
		k := key{r.I("owner_id"), r.I("workspace_id")}
		if by[k] == nil {
			order = append(order, k)
		}
		by[k] = append(by[k], r)
	}
	for _, k := range order {
		if !first(k.user, fmt.Sprintf("tasks:%d:%s", k.ws, day)) {
			continue
		}
		late, lang, ls := 0, s.a.LangOf(k.user), []string{}
		for _, r := range by[k] {
			note := s.a.Dict.T(lang, "due %s", platform.DayText(lang, r.S("due"), "day"))
			if r.S("due") < day {
				late++
				note = s.a.Dict.T(lang, "late since %s", platform.DayText(lang, r.S("due"), "day"))
			}
			ls = append(ls, "- "+r.S("title")+" ("+note+")")
		}
		title := fmt.Sprintf("Your tasks: %d late, %d due soon", late, len(by[k])-late)
		s.a.Notify(k.user, title, "/app/tasks")
		s.mail(by[k][0].S("email"), s.a.Dict.T(lang, title), strings.Join(ls, "\n")+"\n\n"+s.a.Cfg.BaseURL+"/app/tasks")
	}
	_, _ = db.Run("DELETE FROM sent WHERE created_at<?", at.Unix()-60*86400)
}

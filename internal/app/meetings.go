package app

import (
	"database/sql"
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

// Plan is what somebody enters to schedule a meeting.
type Plan struct {
	Title, Goal, Place, Link, Lang string
	Start                          time.Time
	Minutes, Chair                 int64
	Private                        bool
	People                         []int64
	Guests                         []Row // name and email of people without an account
	Agenda                         []Item
	Rule, Until                    string
}

const ahead = 6 // meetings of a series that are kept in the calendar

func readPlan(c *ctx) (Plan, error) {
	p := Plan{Title: platform.Trunc(160, c.F("title")), Goal: platform.Trunc(400, c.F("goal")), Place: platform.Trunc(200, c.F("place")), Link: platform.Trunc(500, c.F("link")), Lang: c.F("lang"), Private: c.F("private") == "1", Rule: c.F("rule"), Until: western.Replace(c.F("until"))}
	t, err := time.ParseInLocation(dayForm+" 15:04", western.Replace(c.F("day")+" "+c.F("time")), platform.Zone)
	if err != nil {
		return p, platform.UserError("Enter the date and the time of the meeting.")
	}
	p.Start = t
	p.Minutes, _ = strconv.ParseInt(western.Replace(c.F("minutes")), 10, 64)
	p.Chair, _ = strconv.ParseInt(c.F("chair"), 10, 64)
	for _, v := range c.Values("people") {
		n, _ := strconv.ParseInt(v, 10, 64)
		p.People = append(p.People, n)
	}
	if p.Guests, err = parseGuests(c.F("guests")); err != nil {
		return p, err
	}
	p.Agenda = parseAgenda(c.F("agenda"))
	return p, nil
}

// parseGuests reads "Name <mail@example.com>", "Name, mail@example.com" or only a name, one per line.
func parseGuests(text string) ([]Row, error) {
	out := []Row{}
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if len(out) == 50 {
			return nil, platform.UserError("Add at most 50 guests.")
		}
		name, email := l, ""
		if i := strings.IndexAny(l, "<,"); i >= 0 {
			name, email = strings.TrimSpace(l[:i]), strings.Trim(strings.TrimSpace(l[i+1:]), "<> ")
		} else if strings.Contains(l, "@") && !strings.Contains(l, " ") {
			email = l
			name, _, _ = strings.Cut(l, "@")
		}
		if email != "" {
			a, err := mail.ParseAddress(email)
			if err != nil {
				return nil, platform.UserError("Check the email address of a guest: " + platform.Trunc(60, email))
			}
			email = strings.ToLower(a.Address)
		}
		if name == "" {
			name = email
		}
		out = append(out, Row{"name": platform.Trunc(100, name), "email": email})
	}
	return out, nil
}

func (s *service) checkPlan(ws int64, p *Plan) error {
	if p.Title == "" {
		return platform.UserError("Enter a title for the meeting.")
	}
	if p.Minutes < 5 || p.Minutes > 720 {
		return platform.UserError("A meeting lasts between 5 minutes and 12 hours.")
	}
	if p.Link != "" && !strings.HasPrefix(p.Link, "https://") && !strings.HasPrefix(p.Link, "http://") {
		return platform.UserError("The call link must start with http:// or https://.")
	}
	if !slices.Contains(platform.Langs, p.Lang) {
		p.Lang = platform.Langs[1]
	}
	if !oneOf(p.Rule, "", "weekly", "fortnightly", "monthly") {
		return platform.UserError("Choose how the meeting repeats.")
	}
	if p.Until != "" && !isDay(p.Until) {
		return platform.UserError("Enter a valid date.")
	}
	ms, err := s.people(ws)
	if err != nil {
		return err
	}
	role := map[int64]string{}
	for _, m := range ms {
		role[m.I("id")] = m.S("role")
	}
	if r := role[p.Chair]; r == "" || r == "viewer" {
		return platform.UserError("Choose a chair from the team. A guest cannot chair a meeting.")
	}
	p.People = append(p.People, p.Chair)
	slices.Sort(p.People)
	p.People = slices.Compact(slices.DeleteFunc(p.People, func(id int64) bool { return role[id] == "" }))
	return nil
}

func meetingNorm(title, goal, place string) string {
	return extract.Normal(title + " " + goal + " " + place)
}

// occurrence is the start of the n-th meeting of a series, counted from 0.
func occurrence(first time.Time, rule string, n int) time.Time {
	switch rule {
	case "weekly":
		return first.AddDate(0, 0, 7*n)
	case "fortnightly":
		return first.AddDate(0, 0, 14*n)
	}
	// the same day of each month, or the last day of a shorter month
	m := time.Date(first.Year(), first.Month()+time.Month(n), 1, first.Hour(), first.Minute(), 0, 0, first.Location())
	return m.AddDate(0, 0, min(first.Day(), m.AddDate(0, 1, -1).Day())-1)
}

// schedule stores a meeting, and the next ones when it repeats.
func (s *service) schedule(ws, by int64, p Plan) (int64, error) {
	if err := s.checkPlan(ws, &p); err != nil {
		return 0, err
	}
	var id, series int64
	err := s.tx(func(t *sql.Tx) error {
		var err error
		if p.Rule != "" {
			if series, err = insert(t, "series", Row{"workspace_id": ws, "rule": p.Rule, "first": p.Start.Unix(), "until": p.Until, "created_at": platform.Now()}); err != nil {
				return err
			}
		}
		id, err = s.place(t, ws, by, series, p)
		return err
	})
	if err == nil && series > 0 {
		err = s.extend(series, time.Now())
	}
	if err == nil {
		s.tell(ws, "meetings")
	}
	return id, err
}

func (s *service) place(t *sql.Tx, ws, by, series int64, p Plan) (int64, error) {
	id, err := insert(t, "meetings", Row{"workspace_id": ws, "series_id": series, "title": p.Title, "goal": p.Goal, "starts_at": p.Start.Unix(), "minutes": p.Minutes, "place": p.Place, "link": p.Link, "lang": p.Lang, "chair_id": p.Chair, "private": p.Private, "norm": meetingNorm(p.Title, p.Goal, p.Place), "created_by": by, "created_at": platform.Now()})
	if err != nil {
		return 0, err
	}
	for _, u := range p.People {
		if _, err := insert(t, "attendees", Row{"meeting_id": id, "workspace_id": ws, "user_id": u}); err != nil {
			return 0, err
		}
	}
	for _, g := range p.Guests {
		if _, err := insert(t, "attendees", Row{"meeting_id": id, "workspace_id": ws, "name": g.S("name"), "email": g.S("email")}); err != nil {
			return 0, err
		}
	}
	for i, it := range p.Agenda {
		if _, err := insert(t, "agenda", Row{"meeting_id": id, "workspace_id": ws, "pos": i, "title": it.Title, "minutes": it.Minutes}); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// extend adds the next meetings of a series until enough of them are in the calendar.
// Each meeting copies the people and the agenda of the one before it.
func (s *service) extend(series int64, at time.Time) error {
	return s.tx(func(t *sql.Tx) error {
		var ws, first, made int64
		var rule, until string
		if err := t.QueryRow("SELECT workspace_id,first,made,rule,until FROM series WHERE id=?", series).Scan(&ws, &first, &made, &rule, &until); err != nil {
			return err
		}
		for range 60 {
			var open, last int64
			if err := t.QueryRow("SELECT (SELECT COUNT(*) FROM meetings WHERE series_id=?1 AND starts_at>?2 AND status<>'cancelled'),COALESCE((SELECT id FROM meetings WHERE series_id=?1 ORDER BY starts_at DESC LIMIT 1),0)", series, at.Unix()).Scan(&open, &last); err != nil {
				return err
			}
			next := occurrence(local(first), rule, int(made))
			if open >= ahead || last == 0 || until != "" && next.Format(dayForm) > until {
				break
			}
			made++
			res, err := t.Exec("INSERT INTO meetings(workspace_id,series_id,title,goal,starts_at,minutes,place,link,lang,chair_id,private,norm,created_by,created_at) SELECT workspace_id,series_id,title,goal,?,minutes,place,link,lang,chair_id,private,norm,created_by,? FROM meetings WHERE id=?", next.Unix(), platform.Now(), last)
			if err != nil {
				return err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := t.Exec("INSERT INTO attendees(meeting_id,workspace_id,user_id,name,email) SELECT ?,workspace_id,user_id,name,email FROM attendees WHERE meeting_id=? ORDER BY id", id, last); err != nil {
				return err
			}
			if _, err := t.Exec("INSERT INTO agenda(meeting_id,workspace_id,pos,title,minutes,owner_id) SELECT ?,workspace_id,pos,title,minutes,owner_id FROM agenda WHERE meeting_id=? ORDER BY pos", id, last); err != nil {
				return err
			}
		}
		_, err := t.Exec("UPDATE series SET made=? WHERE id=?", made, series)
		return err
	})
}

func (s *service) extendAll(at time.Time) {
	rs, _ := s.a.DB.All("SELECT id FROM series WHERE until='' OR until>=?", at.In(platform.Zone).Format(dayForm))
	for _, r := range rs {
		_ = s.extend(r.I("id"), at)
	}
}

// change applies a plan to one meeting, or to it and the later planned ones of its series.
func (s *service) change(m Row, p Plan, later bool) (added []int64, err error) {
	ws := m.I("workspace_id")
	if err := s.checkPlan(ws, &p); err != nil {
		return nil, err
	}
	shift := p.Start.Unix() - m.I("starts_at")
	err = s.tx(func(t *sql.Tx) error {
		if err := bump(t, m.I("id")); err != nil {
			return err
		}
		ids := []int64{m.I("id")}
		if later && m.I("series_id") > 0 {
			rows, err := t.Query("SELECT id FROM meetings WHERE series_id=? AND status='planned' AND starts_at>? AND id<>?", m.I("series_id"), m.I("starts_at"), m.I("id"))
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, id)
			}
			if err := rows.Err(); err != nil {
				return err
			}
			if _, err := t.Exec("UPDATE series SET first=first+? WHERE id=?", shift, m.I("series_id")); err != nil {
				return err
			}
		}
		for _, id := range ids {
			if _, err := t.Exec("UPDATE meetings SET title=?,goal=?,starts_at=starts_at+?,minutes=?,place=?,link=?,lang=?,chair_id=?,private=?,norm=?,seq=seq+1 WHERE id=?", p.Title, p.Goal, shift, p.Minutes, p.Place, p.Link, p.Lang, p.Chair, p.Private, meetingNorm(p.Title, p.Goal, p.Place), id); err != nil {
				return err
			}
			if _, err := t.Exec("DELETE FROM attendees WHERE meeting_id=? AND (user_id=0 OR user_id NOT IN ("+marks(len(p.People))+"))", anys(id, p.People)...); err != nil {
				return err
			}
			for _, u := range p.People {
				ok, err := changed(t, "INSERT INTO attendees(meeting_id,workspace_id,user_id) VALUES(?,?,?) ON CONFLICT DO NOTHING", id, ws, u)
				if err != nil {
					return err
				}
				if ok && id == m.I("id") {
					added = append(added, u)
				}
			}
			for _, g := range p.Guests {
				if _, err := insert(t, "attendees", Row{"meeting_id": id, "workspace_id": ws, "name": g.S("name"), "email": g.S("email")}); err != nil {
					return err
				}
			}
			if err := setAgenda(t, ws, id, p.Agenda); err != nil {
				return err
			}
		}
		return nil
	})
	return added, err
}

// setAgenda replaces the agenda and keeps the time that was spent and the notes of items whose title stays.
func setAgenda(t *sql.Tx, ws, meeting int64, items []Item) error {
	rows, err := t.Query("SELECT id,title FROM agenda WHERE meeting_id=? ORDER BY pos", meeting)
	if err != nil {
		return err
	}
	old := map[string][]int64{}
	all := []int64{}
	for rows.Next() {
		var id int64
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			rows.Close()
			return err
		}
		old[title], all = append(old[title], id), append(all, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	kept := map[int64]bool{}
	for i, it := range items {
		if ids := old[it.Title]; len(ids) > 0 {
			kept[ids[0]], old[it.Title] = true, ids[1:]
			if _, err := t.Exec("UPDATE agenda SET pos=?,minutes=? WHERE id=?", i, it.Minutes, ids[0]); err != nil {
				return err
			}
			continue
		}
		if _, err := insert(t, "agenda", Row{"meeting_id": meeting, "workspace_id": ws, "pos": i, "title": it.Title, "minutes": it.Minutes}); err != nil {
			return err
		}
	}
	for _, id := range all {
		if kept[id] {
			continue
		}
		// notes of a removed item stay, under "Other notes"
		if _, err := t.Exec("UPDATE blocks SET agenda_id=0 WHERE agenda_id=?", id); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE meetings SET item_id=0,item_since=0 WHERE id=? AND item_id=?", meeting, id); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM agenda WHERE id=?", id); err != nil {
			return err
		}
	}
	return nil
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", max(1, n)), ",") }

func anys(first int64, ids []int64) []any {
	out := []any{first}
	for _, i := range ids {
		out = append(out, i)
	}
	if len(ids) == 0 {
		out = append(out, 0)
	}
	return out
}

// attendees lists the invited people with their names.
func (s *service) attendees(meeting int64) ([]Row, error) {
	return s.a.DB.All("SELECT x.id,x.user_id,x.rsvp,x.present,COALESCE(u.name,x.name) AS name,COALESCE(u.email,x.email) AS email,COALESCE(u.lang,'') AS lang,m.role FROM attendees x LEFT JOIN users u ON u.id=x.user_id AND x.user_id>0 LEFT JOIN members m ON m.user_id=x.user_id AND m.workspace_id=x.workspace_id WHERE x.meeting_id=? ORDER BY x.user_id=0,x.id", meeting)
}

func (s *service) agenda(meeting int64) ([]Row, error) {
	return s.a.DB.All("SELECT * FROM agenda WHERE meeting_id=? ORDER BY pos,id", meeting)
}

// carriedFor lists the tasks that come along from earlier meetings. Before a meeting starts these are
// the open tasks of its series; the start fixes the list.
func (s *service) carriedFor(v view, m Row) ([]Row, error) {
	if m.I("series_id") == 0 {
		return nil, nil
	}
	if m.I("started_at") > 0 {
		return s.a.DB.All("SELECT t.*,(SELECT COUNT(*) FROM carried c WHERE c.task_id=t.id) AS times FROM tasks t JOIN carried k ON k.task_id=t.id WHERE k.meeting_id=? AND "+v.tasks()+" ORDER BY t.due='',t.due,t.id", m.I("id"))
	}
	return s.a.DB.All("SELECT t.*,(SELECT COUNT(*) FROM carried c WHERE c.task_id=t.id) AS times FROM tasks t JOIN meetings o ON o.id=t.meeting_id WHERE t.series_id=? AND t.status IN('open','doing') AND o.starts_at<? AND "+v.tasks()+" ORDER BY t.due='',t.due,t.id", m.I("series_id"), m.I("starts_at"))
}

func (s *service) invite(m Row, by int64, users []int64) {
	for _, u := range users {
		if u != by {
			s.a.Notify(u, "You are invited: "+m.S("title"), fmt.Sprintf("/app/meetings/%d", m.I("id")))
		}
	}
}

func href(m Row, tab string) string { return fmt.Sprintf("/app/meetings/%d%s", m.I("id"), tab) }

func (s *service) meetingRoutes() {
	a := s.a
	a.Member("GET /app/meetings", "viewer", func(c *ctx) error {
		v, past := look(c), c.F("show") == "past"
		q := "SELECT m.*,(SELECT COUNT(*) FROM attendees x WHERE x.meeting_id=m.id) AS people,(SELECT COUNT(*) FROM tasks t WHERE t.meeting_id=m.id) AS tasks,(SELECT COUNT(*) FROM tasks t WHERE t.meeting_id=m.id AND t.status='done') AS done,(SELECT COUNT(*) FROM blocks b WHERE b.meeting_id=m.id AND b.kind='decision') AS decisions,(SELECT rsvp FROM attendees x WHERE x.meeting_id=m.id AND x.user_id=?) AS rsvp,(SELECT rule FROM series r WHERE r.id=m.series_id) AS rule FROM meetings m WHERE " + v.meetings()
		from := midnight(today())
		if past {
			q += " AND (m.starts_at<? OR m.status='done') AND m.status<>'cancelled' ORDER BY m.starts_at DESC LIMIT 100"
		} else {
			q += " AND m.starts_at>=? AND m.status<>'done' ORDER BY m.starts_at LIMIT 60"
		}
		rs, err := a.DB.All(q, c.UID(), from)
		if err != nil {
			return err
		}
		type day struct {
			Day  string
			Rows []Row
		}
		days := []day{}
		for _, r := range rs {
			d := local(r.I("starts_at")).Format(dayForm)
			if n := len(days); n == 0 || days[n-1].Day != d {
				days = append(days, day{Day: d})
			}
			days[len(days)-1].Rows = append(days[len(days)-1].Rows, r)
		}
		return c.Render("meetings", Row{"Title": "Meetings", "Days": days, "Past": past, "Today": today(), "Names": s.names(c.WSID())})
	})
	a.Member("GET /app/meetings/new", "manager", func(c *ctx) error {
		ps, err := s.people(c.WSID())
		if err != nil {
			return err
		}
		ts, err := a.DB.All("SELECT * FROM agenda_templates WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		at := now().Add(time.Hour).Truncate(time.Hour)
		m := Row{"day": at.Format(dayForm), "time": at.Format("15:04"), "minutes": 60, "chair_id": c.UID(), "lang": c.Lang(), "private": 0}
		if t, _ := a.DB.One("SELECT * FROM agenda_templates WHERE workspace_id=? AND id=?", c.WSID(), c.F("template")); t != nil {
			m["title"], m["goal"], m["agenda"], m["template"] = t["name"], t["goal"], t["items"], t["id"]
		}
		return c.Render("meeting_form", Row{"Title": "New meeting", "M": m, "People": ps, "Templates": ts, "In": map[int64]bool{c.UID(): true}, "New": true})
	})
	a.Member("POST /app/meetings", "manager", func(c *ctx) error {
		p, err := readPlan(c)
		if err != nil {
			return err
		}
		if err := s.checkPlan(c.WSID(), &p); err != nil {
			return err
		}
		if err := a.Spend(c.WSID(), "meetings", 1); err != nil {
			return err
		}
		id, err := s.schedule(c.WSID(), c.UID(), p)
		if err != nil {
			return err
		}
		c.Audit("meeting.create", p.Title)
		s.invite(Row{"id": id, "title": p.Title}, c.UID(), p.People)
		return c.Go(fmt.Sprintf("/app/meetings/%d", id), "The meeting is in the calendar.")
	})
	a.Member("GET /app/meetings/{id}", "viewer", func(c *ctx) error {
		d, err := s.frame(c, "plan")
		if err != nil {
			return err
		}
		m := d["M"].(Row)
		if d["Carried"], err = s.carriedFor(look(c), m); err != nil {
			return err
		}
		if m.I("series_id") > 0 {
			if d["Series"], err = a.DB.All("SELECT * FROM (SELECT m.id,m.starts_at,m.status,m.min_status FROM meetings m WHERE m.series_id=? AND "+look(c).meetings()+" ORDER BY ABS(m.starts_at-?) LIMIT 7) ORDER BY starts_at", m.I("series_id"), m.I("starts_at")); err != nil {
				return err
			}
			r, _ := a.DB.One("SELECT rule FROM series WHERE id=?", m.I("series_id"))
			d["Rule"] = r.S("rule")
		}
		return c.Render("meeting", d)
	})
	a.Member("GET /app/meetings/{id}/edit", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		if !leads(c, m) {
			return platform.ErrForbidden
		}
		ps, err := s.people(c.WSID())
		if err != nil {
			return err
		}
		xs, err := s.attendees(m.I("id"))
		if err != nil {
			return err
		}
		in, guests := map[int64]bool{}, []string{}
		for _, x := range xs {
			if x.I("user_id") > 0 {
				in[x.I("user_id")] = true
			} else if x.S("email") != "" {
				guests = append(guests, x.S("name")+" <"+x.S("email")+">")
			} else {
				guests = append(guests, x.S("name"))
			}
		}
		items, err := s.agenda(m.I("id"))
		if err != nil {
			return err
		}
		ls := []string{}
		for _, it := range items {
			ls = append(ls, fmt.Sprintf("%s | %d", it.S("title"), it.I("minutes")))
		}
		at := local(m.I("starts_at"))
		m["day"], m["time"], m["agenda"], m["guests"] = at.Format(dayForm), at.Format("15:04"), strings.Join(ls, "\n"), strings.Join(guests, "\n")
		return c.Render("meeting_form", Row{"Title": "Change meeting", "M": m, "People": ps, "In": in, "New": false})
	})
	a.Member("POST /app/meetings/{id}", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		if !leads(c, m) {
			return platform.ErrForbidden
		}
		p, err := readPlan(c)
		if err != nil {
			return err
		}
		added, err := s.change(m, p, c.F("scope") == "later")
		if err != nil {
			return err
		}
		c.Audit("meeting.update", p.Title)
		s.invite(Row{"id": m.I("id"), "title": p.Title}, c.UID(), added)
		if p.Start.Unix() != m.I("starts_at") {
			for _, u := range p.People {
				if u != c.UID() && !slices.Contains(added, u) {
					a.Notify(u, "New time for a meeting: "+p.Title, href(m, ""))
				}
			}
		}
		s.touch(m.I("id"))
		s.tell(c.WSID(), "meetings")
		return c.Go(href(m, ""), "Saved.")
	})
	a.Member("POST /app/meetings/{id}/cancel", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		if !leads(c, m) {
			return platform.ErrForbidden
		}
		ok := false
		if err := s.tx(func(t *sql.Tx) error {
			var err error
			if ok, err = changed(t, "UPDATE meetings SET status='cancelled',seq=seq+1 WHERE id=? AND status='planned'", m.I("id")); err != nil || !ok || c.F("scope") != "later" || m.I("series_id") == 0 {
				return err
			}
			if _, err := t.Exec("UPDATE meetings SET status='cancelled',seq=seq+1 WHERE series_id=? AND status='planned' AND starts_at>?", m.I("series_id"), m.I("starts_at")); err != nil {
				return err
			}
			_, err = t.Exec("UPDATE series SET until=? WHERE id=?", addDays(local(m.I("starts_at")).Format(dayForm), -1), m.I("series_id"))
			return err
		}); err != nil {
			return err
		}
		if !ok {
			return platform.UserError("Only a planned meeting can be cancelled.")
		}
		if m.I("series_id") > 0 && c.F("scope") != "later" {
			if err := s.extend(m.I("series_id"), time.Now()); err != nil {
				return err
			}
		}
		xs, _ := s.attendees(m.I("id"))
		for _, x := range xs {
			if x.S("role") != "" && x.I("user_id") != c.UID() {
				a.Notify(x.I("user_id"), "Cancelled: "+m.S("title"), href(m, ""))
			}
		}
		c.Audit("meeting.cancel", m.S("title"))
		s.touch(m.I("id"))
		s.tell(c.WSID(), "meetings")
		return c.Go("/app/meetings", "The meeting is cancelled.")
	})
	a.Member("POST /app/meetings/{id}/rsvp", "viewer", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		if !oneOf(c.F("rsvp"), "yes", "maybe", "no") {
			return platform.UserError("Choose an answer.")
		}
		n, err := a.DB.Changed("UPDATE attendees SET rsvp=? WHERE meeting_id=? AND user_id=?", c.F("rsvp"), m.I("id"), c.UID())
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.UserError("You are not on the list of this meeting.")
		}
		s.touch(m.I("id"))
		return c.Go(href(m, ""), "Your answer is saved.")
	})
}

// frame loads what every page of a meeting shows.
func (s *service) frame(c *ctx, tab string) (Row, error) {
	m, err := s.meeting(look(c), c.ID("id"))
	if err != nil {
		return nil, err
	}
	id := m.I("id")
	xs, err := s.attendees(id)
	if err != nil {
		return nil, err
	}
	items, err := s.agenda(id)
	if err != nil {
		return nil, err
	}
	mine := Row(nil)
	for _, x := range xs {
		if x.I("user_id") == c.UID() {
			mine = x
		}
	}
	total := int64(0)
	for _, it := range items {
		total += it.I("minutes")
	}
	open := m.S("min_status") == "draft" && m.S("status") != "cancelled"
	return Row{"Title": m.S("title"), "Own": true, "M": m, "Tab": tab, "People": xs, "Agenda": items, "Total": total, "Me": mine, "Names": s.names(c.WSID()), "Leads": leads(c, m), "Approves": approves(c, m), "Open": open, "Write": open && c.Can("editor"),
		"Found": s.a.DB.Int("SELECT COUNT(*) FROM suggestions WHERE meeting_id=? AND status='open'", id), "Now": platform.Now(), "Today": today()}, nil
}

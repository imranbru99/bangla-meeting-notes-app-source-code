package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

func body(c *ctx, into any) error {
	if json.NewDecoder(c.R.Body).Decode(into) != nil {
		return platform.UserError("Send a JSON object.")
	}
	return nil
}

func meetingJSON(m Row, names map[int64]string) Row {
	return Row{"id": m["id"], "title": m["title"], "goal": m["goal"], "starts_at": local(m.I("starts_at")).Format(time.RFC3339), "minutes": m["minutes"], "place": m["place"], "link": m["link"], "language": m["lang"], "status": m["status"], "chair": names[m.I("chair_id")], "private": m.B("private"), "minutes_status": m["min_status"], "minutes_version": m["min_version"], "series_id": m["series_id"]}
}

func taskJSON(t Row, names map[int64]string) Row {
	out := Row{"id": t["id"], "title": t["title"], "note": t["note"], "owner_id": t["owner_id"], "owner": names[t.I("owner_id")], "due": t["due"], "priority": t["priority"], "status": t["status"], "meeting_id": t["meeting_id"], "late": t.B("late")}
	if t.I("done_at") > 0 {
		out["done_at"] = local(t.I("done_at")).Format(time.RFC3339)
	}
	return out
}

func (s *service) apiRoutes() {
	a := s.a
	a.API("GET /api/v1/meetings", "viewer", func(c *ctx) error {
		from, to := c.F("from"), c.F("to")
		if !isDay(from) {
			from = addDays(today(), -30)
		}
		if !isDay(to) {
			to = addDays(today(), 60)
		}
		rs, err := a.DB.All("SELECT m.* FROM meetings m WHERE "+look(c).meetings()+" AND m.starts_at>=? AND m.starts_at<? ORDER BY m.starts_at LIMIT 200", midnight(from), midnight(addDays(to, 1)))
		if err != nil {
			return err
		}
		names, out := s.names(c.WSID()), []Row{}
		for _, m := range rs {
			out = append(out, meetingJSON(m, names))
		}
		return c.JSON(200, Row{"data": out})
	})
	a.API("GET /api/v1/meetings/{id}", "viewer", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		d, err := s.draft(m)
		if err != nil {
			return err
		}
		out := meetingJSON(m, s.names(c.WSID()))
		out["attendees"], out["agenda"], out["decisions"], out["questions"], out["tasks"], out["carried"] = d.People, d.Parts, d.Decisions, d.Questions, d.Tasks, d.Carried
		return c.JSON(200, out)
	})
	a.API("POST /api/v1/meetings", "editor", func(c *ctx) error {
		if c.Member != "manager" && c.Member != "owner" {
			return platform.ErrForbidden
		}
		var in struct {
			Title, Goal, Start, Place, Link, Language, Repeat, Until string
			Minutes                                                  int64
			Private                                                  bool
			Attendees, Agenda                                        []string
		}
		if err := body(c, &in); err != nil {
			return err
		}
		at, err := time.Parse(time.RFC3339, in.Start)
		if err != nil {
			return platform.UserError("start must be a time such as 2027-01-10T15:00:00+06:00.")
		}
		p := Plan{Title: platform.Trunc(160, strings.TrimSpace(in.Title)), Goal: platform.Trunc(400, in.Goal), Place: platform.Trunc(200, in.Place), Link: platform.Trunc(500, in.Link), Lang: in.Language, Start: at.In(platform.Zone), Minutes: in.Minutes, Private: in.Private, Chair: c.UID(), Agenda: parseAgenda(strings.Join(in.Agenda, "\n")), Rule: in.Repeat, Until: in.Until}
		if p.Minutes == 0 {
			p.Minutes = 60
		}
		for _, e := range in.Attendees {
			if u, _ := a.DB.One("SELECT u.id FROM users u JOIN members k ON k.user_id=u.id WHERE k.workspace_id=? AND u.email=?", c.WSID(), strings.ToLower(e)); u != nil {
				p.People = append(p.People, u.I("id"))
			} else if g, err := parseGuests(e); err != nil {
				return err
			} else {
				p.Guests = append(p.Guests, g...)
			}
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
		m, err := s.meeting(look(c), id)
		if err != nil {
			return err
		}
		return c.JSON(201, meetingJSON(m, s.names(c.WSID())))
	})
	a.API("POST /api/v1/meetings/{id}/notes", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		var in struct{ Text string }
		if err := body(c, &in); err != nil {
			return err
		}
		n, err := s.addLines(m, 0, c.UID(), "import", extract.Transcript(in.Text))
		if err != nil {
			return err
		}
		s.touch(m.I("id"))
		fs, err := a.DB.All("SELECT f.id,f.kind,f.title,f.owner_id,f.due,b.text AS source FROM suggestions f JOIN blocks b ON b.id=f.block_id WHERE f.meeting_id=? AND f.status='open' ORDER BY b.pos", m.I("id"))
		if err != nil {
			return err
		}
		return c.JSON(201, Row{"lines": n, "findings": fs, "review": a.Cfg.BaseURL + href(m, "/review")})
	})
	a.API("GET /api/v1/tasks", "viewer", func(c *ctx) error {
		q := "AND t.status<>'dropped'"
		if st := c.F("status"); oneOf(st, "open", "doing", "done") {
			q = "AND t.status='" + st + "'"
		}
		rs, err := s.taskList(look(c), Row{"n": c.F("owner_id")}.I("n"), q+" ORDER BY t.due='',t.due,t.id LIMIT 500")
		if err != nil {
			return err
		}
		names, out := s.names(c.WSID()), []Row{}
		for _, t := range rs {
			out = append(out, taskJSON(t, names))
		}
		return c.JSON(200, Row{"data": out})
	})
	a.API("POST /api/v1/tasks", "editor", func(c *ctx) error {
		var in struct {
			Title, Note, Due, Priority string
			OwnerID                    int64 `json:"owner_id"`
			MeetingID                  int64 `json:"meeting_id"`
		}
		if err := body(c, &in); err != nil {
			return err
		}
		id, err := s.newTask(look(c), Row{"title": in.Title, "note": in.Note, "due": in.Due, "priority": in.Priority, "owner_id": in.OwnerID, "meeting_id": in.MeetingID})
		if err != nil {
			return err
		}
		t, err := s.task(look(c), id)
		if err != nil {
			return err
		}
		return c.JSON(201, taskJSON(t, s.names(c.WSID())))
	})
	a.API("PATCH /api/v1/tasks/{id}", "editor", func(c *ctx) error {
		t, err := s.task(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		var in map[string]any
		if err := body(c, &in); err != nil {
			return err
		}
		to := Row{}
		for _, k := range []string{"title", "note", "due", "priority", "status"} {
			if v, ok := in[k]; ok {
				to[k] = strings.TrimSpace(fmt.Sprint(v))
			}
		}
		if v, ok := in["owner_id"]; ok {
			to["owner_id"] = Row{"n": v}.I("n")
		}
		if err := s.setTask(look(c), t, to); err != nil {
			return err
		}
		if t, err = s.task(look(c), t.I("id")); err != nil {
			return err
		}
		return c.JSON(200, taskJSON(t, s.names(c.WSID())))
	})
	a.API("GET /api/v1/decisions", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT b.id,b.text,b.state,b.answer AS note,b.meeting_id,m.title AS meeting,m.starts_at FROM blocks b JOIN meetings m ON m.id=b.meeting_id WHERE b.kind='decision' AND " + look(c).meetings() + " ORDER BY m.starts_at DESC,b.pos LIMIT 500")
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["day"] = local(r.I("starts_at")).Format(dayForm)
			delete(r, "starts_at")
		}
		return c.JSON(200, Row{"data": rs})
	})
	a.API("GET /api/v1/search", "viewer", func(c *ctx) error {
		hits, err := s.search(look(c), c.F("q"))
		if err != nil {
			return err
		}
		out := []Row{}
		for _, h := range hits {
			out = append(out, Row{"kind": h.Kind, "text": h.Text, "in": h.Where, "url": a.Cfg.BaseURL + h.Link})
		}
		return c.JSON(200, Row{"data": out})
	})
}

package app

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

var states = []string{"open", "doing", "done"}

// setTask writes changes of a task with their history. Open minutes that show the task get a new revision.
func (s *service) setTask(v view, t Row, to Row) error {
	sets, args, events := []string{"updated_at=?"}, []any{platform.Now()}, [][2]string{}
	put := func(k string, val any) { sets, args = append(sets, k+"=?"), append(args, val) }
	if x, ok := to["status"]; ok && x != t.S("status") {
		if !oneOf(to.S("status"), "open", "doing", "done", "dropped") {
			return platform.UserError("Choose a valid status.")
		}
		put("status", x)
		done := int64(0)
		if x == "done" {
			done = platform.Now()
		}
		put("done_at", done)
		events = append(events, [2]string{"status", to.S("status")})
	}
	if x, ok := to["title"]; ok && x != t.S("title") {
		title := platform.Trunc(200, to.S("title"))
		if title == "" {
			return platform.UserError("Enter what has to be done.")
		}
		put("title", title)
		events = append(events, [2]string{"title", title})
	}
	if x, ok := to["note"]; ok && x != t.S("note") {
		put("note", platform.Trunc(4000, to.S("note")))
	}
	if _, ok := to["owner_id"]; ok && to.I("owner_id") != t.I("owner_id") {
		if to.I("owner_id") > 0 && !s.isMember(v.ws, to.I("owner_id")) {
			return platform.UserError("Choose a person from the team.")
		}
		put("owner_id", to.I("owner_id"))
		events = append(events, [2]string{"owner", to.S("owner_id")})
	}
	if x, ok := to["due"]; ok && x != t.S("due") {
		if to.S("due") != "" && !isDay(to.S("due")) {
			return platform.UserError("Enter a valid date.")
		}
		put("due", x)
		events = append(events, [2]string{"due", to.S("due")})
	}
	if x, ok := to["priority"]; ok && x != t.S("priority") {
		if !oneOf(to.S("priority"), "low", "normal", "high") {
			return platform.UserError("Choose a valid priority.")
		}
		put("priority", x)
	}
	if len(sets) == 1 {
		return nil
	}
	title, note := t.S("title"), t.S("note")
	if _, ok := to["title"]; ok {
		title = to.S("title")
	}
	if _, ok := to["note"]; ok {
		note = to.S("note")
	}
	put("norm", extract.Normal(title+" "+note))
	err := s.tx(func(x *sql.Tx) error {
		if _, err := x.Exec("UPDATE tasks SET "+strings.Join(sets, ",")+" WHERE id=? AND workspace_id=?", append(args, t.I("id"), v.ws)...); err != nil {
			return err
		}
		for _, e := range events {
			if _, err := insert(x, "task_notes", Row{"task_id": t.I("id"), "workspace_id": v.ws, "user_id": v.uid, "event": e[0], "body": e[1], "created_at": platform.Now()}); err != nil {
				return err
			}
		}
		_, err := x.Exec("UPDATE meetings SET rev=rev+1 WHERE min_status='draft' AND (id=? OR id IN(SELECT meeting_id FROM carried WHERE task_id=?))", t.I("meeting_id"), t.I("id"))
		return err
	})
	if err != nil {
		return err
	}
	link := fmt.Sprintf("/app/tasks/%d", t.I("id"))
	if o := to.I("owner_id"); to["owner_id"] != nil && o != t.I("owner_id") && o > 0 && o != v.uid {
		s.a.Notify(o, "New task for you: "+t.S("title"), link)
	}
	if to.S("status") == "done" && t.S("status") != "done" && t.I("created_by") > 0 && t.I("created_by") != v.uid && s.isMember(v.ws, t.I("created_by")) {
		s.a.Notify(t.I("created_by"), "Done: "+t.S("title"), link)
	}
	s.tell(v.ws, "tasks")
	if t.I("meeting_id") > 0 {
		s.touch(t.I("meeting_id"))
	}
	return nil
}

// newTask adds a task by hand, with or without a meeting.
func (s *service) newTask(v view, r Row) (int64, error) {
	title := platform.Trunc(200, strings.TrimSpace(r.S("title")))
	if title == "" {
		return 0, platform.UserError("Enter what has to be done.")
	}
	if r.S("due") != "" && !isDay(r.S("due")) {
		return 0, platform.UserError("Enter a valid date.")
	}
	if r.I("owner_id") > 0 && !s.isMember(v.ws, r.I("owner_id")) {
		return 0, platform.UserError("Choose a person from the team.")
	}
	p := r.S("priority")
	if !oneOf(p, "low", "normal", "high") {
		p = "normal"
	}
	series := int64(0)
	if r.I("meeting_id") > 0 {
		m, err := s.meeting(v, r.I("meeting_id"))
		if err != nil {
			return 0, err
		}
		series = m.I("series_id")
	}
	id := int64(0)
	err := s.tx(func(t *sql.Tx) error {
		if r.I("meeting_id") > 0 {
			if err := bump(t, r.I("meeting_id")); err != nil {
				return err
			}
		}
		var err error
		id, err = insert(t, "tasks", Row{"workspace_id": v.ws, "meeting_id": r.I("meeting_id"), "series_id": series, "title": title, "note": platform.Trunc(4000, r.S("note")), "owner_id": r.I("owner_id"), "due": r.S("due"), "priority": p, "norm": extract.Normal(title + " " + r.S("note")), "created_by": v.uid, "created_at": platform.Now(), "updated_at": platform.Now()})
		return err
	})
	if err != nil {
		return 0, err
	}
	if o := r.I("owner_id"); o > 0 && o != v.uid {
		s.a.Notify(o, "New task for you: "+title, fmt.Sprintf("/app/tasks/%d", id))
	}
	s.tell(v.ws, "tasks")
	return id, nil
}

// works reports whether the person may move this task: members may, a guest only their own.
func works(c *ctx, t Row) bool {
	return c.Can("editor") || c.Member == "" && t.I("owner_id") == c.UID()
}

// taskSelect names the meeting of a task only to those who may see that meeting.
func (v view) taskSelect() string {
	return "SELECT t.*,m.title AS meeting,(SELECT COUNT(*) FROM task_notes n WHERE n.task_id=t.id AND n.event='') AS comments,(SELECT COUNT(*) FROM carried k WHERE k.task_id=t.id) AS times FROM tasks t LEFT JOIN meetings m ON m.id=t.meeting_id AND " + v.meetings()
}

// taskList finds tasks. who is a user id, 0 for everybody or -1 for nobody.
func (s *service) taskList(v view, who int64, extra string, args ...any) ([]Row, error) {
	q := v.taskSelect() + " WHERE " + v.tasks()
	switch {
	case who > 0:
		q += fmt.Sprintf(" AND t.owner_id=%d", who)
	case who < 0:
		q += " AND t.owner_id=0"
	}
	rs, err := s.a.DB.All(q+" "+extra, args...)
	if err != nil {
		return nil, err
	}
	day := today()
	for _, t := range rs {
		late(t, day)
	}
	return rs, nil
}

// late marks an unfinished task whose day is over.
func late(t Row, day string) {
	if oneOf(t.S("status"), "open", "doing") && t.S("due") != "" {
		if t.S("due") < day {
			t["late"] = 1
		} else if t.S("due") == day {
			t["now"] = 1
		}
	}
}

func (s *service) taskRoutes() {
	a := s.a
	a.Member("GET /app/tasks", "viewer", func(c *ctx) error {
		v := look(c)
		who := c.F("who")
		if who == "" {
			who = "me"
		}
		id := int64(0)
		switch who {
		case "me":
			id = c.UID()
		case "none":
			id = -1
		case "all":
		default:
			id = Row{"n": who}.I("n")
		}
		rs, err := s.taskList(v, id, "AND t.status<>'dropped' AND (t.status<>'done' OR t.done_at>?) ORDER BY t.due='',t.due,CASE t.priority WHEN 'high' THEN 0 WHEN 'normal' THEN 1 ELSE 2 END,t.id LIMIT 600", platform.Now()-21*86400)
		if err != nil {
			return err
		}
		type column struct {
			Key  string
			Rows []Row
		}
		cols := []column{}
		for _, st := range states {
			col := column{Key: st}
			for _, t := range rs {
				if t["may"] = works(c, t); t.S("status") == st {
					col.Rows = append(col.Rows, t)
				}
			}
			cols = append(cols, col)
		}
		ps := []Row{}
		if c.Can("editor") {
			if ps, err = s.people(c.WSID()); err != nil {
				return err
			}
		}
		list := c.F("view") == "list"
		return c.Render("tasks", Row{"Title": "Tasks", "Cols": cols, "Rows": rs, "Who": who, "People": ps, "Names": s.names(c.WSID()), "List": list, "Today": today(), "States": states, "Back": c.R.URL.RequestURI()})
	})
	a.Member("GET /app/tasks/export.csv", "viewer", func(c *ctx) error {
		rs, err := s.taskList(look(c), 0, "ORDER BY t.id")
		if err != nil {
			return err
		}
		names := s.names(c.WSID())
		c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
		c.W.Header().Set("Content-Disposition", `attachment; filename="tasks.csv"`)
		_, _ = c.W.Write([]byte("\ufeff")) // spreadsheet programs need it to read Bangla
		w := csv.NewWriter(c.W)
		_ = w.Write([]string{"id", "title", "owner", "due", "priority", "status", "meeting", "done"})
		for _, t := range rs {
			done := ""
			if t.I("done_at") > 0 {
				done = local(t.I("done_at")).Format(dayForm)
			}
			_ = w.Write([]string{t.S("id"), safe(t.S("title")), safe(names[t.I("owner_id")]), t.S("due"), t.S("priority"), t.S("status"), safe(t.S("meeting")), done})
		}
		w.Flush()
		return w.Error()
	})
	a.Member("POST /app/tasks", "editor", func(c *ctx) error {
		due, err := cleanDay(c, "due")
		if err != nil {
			return err
		}
		if _, err := s.newTask(look(c), Row{"title": c.F("title"), "owner_id": Row{"n": c.F("owner")}.I("n"), "due": due, "priority": c.F("priority"), "meeting_id": Row{"n": c.F("meeting")}.I("n")}); err != nil {
			return err
		}
		if m := (Row{"n": c.F("meeting")}).I("n"); m > 0 {
			return c.Go(fmt.Sprintf("/app/meetings/%d/minutes", m), "The task is added.")
		}
		who := "all"
		if c.F("owner") == fmt.Sprint(c.UID()) {
			who = "me"
		}
		return c.Go("/app/tasks?who="+who, "The task is added.")
	})
	a.Member("GET /app/tasks/{id}", "viewer", func(c *ctx) error {
		v := look(c)
		t, err := s.task(v, c.ID("id"))
		if err != nil {
			return err
		}
		late(t, today())
		log, err := a.DB.All("SELECT * FROM task_notes WHERE task_id=? ORDER BY id", t.I("id"))
		if err != nil {
			return err
		}
		names := s.names(c.WSID())
		for _, l := range log {
			if l.S("event") == "owner" {
				l["body"] = names[Row{"n": l.S("body")}.I("n")]
			}
		}
		// the meeting shows only to those who may see it
		m, _ := s.meeting(v, t.I("meeting_id"))
		var line Row
		if m != nil && t.I("block_id") > 0 {
			line, _ = a.DB.One("SELECT text,speaker FROM blocks WHERE id=?", t.I("block_id"))
		}
		ps := []Row{}
		if c.Can("editor") {
			if ps, err = s.people(c.WSID()); err != nil {
				return err
			}
		}
		return c.Render("task", Row{"Title": t.S("title"), "Own": true, "T": t, "Log": log, "Names": names, "People": ps, "M": m, "Line": line, "May": works(c, t), "Times": a.DB.Int("SELECT COUNT(*) FROM carried WHERE task_id=?", t.I("id"))})
	})
	a.Member("POST /app/tasks/{id}", "editor", func(c *ctx) error {
		t, err := s.task(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		due, err := cleanDay(c, "due")
		if err != nil {
			return err
		}
		if err := s.setTask(look(c), t, Row{"title": c.F("title"), "note": c.F("note"), "owner_id": Row{"n": c.F("owner")}.I("n"), "due": due, "priority": c.F("priority"), "status": c.F("status")}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/tasks/%d", t.I("id")), "Saved.")
	})
	a.Member("POST /app/tasks/{id}/status", "viewer", func(c *ctx) error {
		t, err := s.task(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		if !works(c, t) {
			return platform.ErrForbidden
		}
		if err := s.setTask(look(c), t, Row{"status": c.F("status")}); err != nil {
			return err
		}
		return c.Go(safeBack(c.F("back"), fmt.Sprintf("/app/tasks/%d", t.I("id"))), "")
	})
	a.Member("POST /app/tasks/{id}/comment", "viewer", func(c *ctx) error {
		t, err := s.task(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		if c.F("body") == "" {
			return platform.UserError("Write something first.")
		}
		if _, err := a.DB.Insert("task_notes", Row{"task_id": t.I("id"), "workspace_id": c.WSID(), "user_id": c.UID(), "body": platform.Trunc(4000, c.F("body")), "created_at": platform.Now()}); err != nil {
			return err
		}
		link := fmt.Sprintf("/app/tasks/%d", t.I("id"))
		for _, u := range []int64{t.I("owner_id"), t.I("created_by")} {
			if u > 0 && u != c.UID() && s.isMember(c.WSID(), u) {
				a.Notify(u, c.User.S("name")+" wrote about: "+t.S("title"), link)
				if t.I("owner_id") == t.I("created_by") {
					break
				}
			}
		}
		s.tell(c.WSID(), "tasks")
		return c.Go(link, "")
	})
}

// safeBack accepts only addresses inside of the panel.
func safeBack(to, other string) string {
	if strings.HasPrefix(to, "/app") && !strings.Contains(to, `\`) {
		return to
	}
	return other
}

// safe stops spreadsheet programs from running a text as a formula.
func safe(s string) string {
	if s != "" && strings.ContainsAny(s[:1], "=+-@\t\r") {
		return "'" + s
	}
	return s
}

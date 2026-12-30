package app

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

const longest = 4000 // characters of one line

var kinds = []string{"note", extract.Decision, extract.Action, extract.Question}

// lobby knows who has a meeting room open.
type lobby struct {
	mu sync.Mutex
	in map[int64]map[int64]int // meeting -> user -> open tabs
}

func newLobby() *lobby { return &lobby{in: map[int64]map[int64]int{}} }

func (l *lobby) move(meeting, user int64, n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.in[meeting] == nil {
		l.in[meeting] = map[int64]int{}
	}
	l.in[meeting][user] += n
	if l.in[meeting][user] <= 0 {
		delete(l.in[meeting], user)
	}
	if len(l.in[meeting]) == 0 {
		delete(l.in, meeting)
	}
}

func (l *lobby) here(meeting int64) []int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []int64{}
	for u := range l.in[meeting] {
		out = append(out, u)
	}
	slices.Sort(out)
	return out
}

// Clash is returned when somebody else saved the line first.
type Clash struct {
	Text    string
	By      int64
	Version int64
}

func (Clash) Error() string { return "the line was changed" }

// addLine puts a line after another one, or at the end of an agenda item when after is 0.
func (s *service) addLine(m Row, r Row, after int64) (int64, error) {
	text := strings.TrimSpace(strings.ReplaceAll(r.S("text"), "\r", ""))
	if len([]rune(text)) > longest {
		return 0, platform.UserError("This line is too long. Split it into several lines.")
	}
	id := int64(0)
	err := s.tx(func(t *sql.Tx) error {
		if err := bump(t, m.I("id")); err != nil {
			return err
		}
		item := r.I("agenda_id")
		var pos float64
		if after > 0 {
			var next sql.NullFloat64
			if err := t.QueryRow("SELECT pos,agenda_id FROM blocks WHERE id=? AND meeting_id=?", after, m.I("id")).Scan(&pos, &item); errors.Is(err, sql.ErrNoRows) {
				return platform.UserError("The line above was removed. Add the text at the end.")
			} else if err != nil {
				return err
			}
			if err := t.QueryRow("SELECT MIN(pos) FROM blocks WHERE meeting_id=? AND pos>?", m.I("id"), pos).Scan(&next); err != nil {
				return err
			}
			if next.Valid && next.Float64-pos < 1e-6 { // no room left: number the lines again
				if _, err := t.Exec("UPDATE blocks SET pos=(SELECT COUNT(*) FROM blocks x WHERE x.meeting_id=blocks.meeting_id AND (x.pos<blocks.pos OR x.pos=blocks.pos AND x.id<=blocks.id)) WHERE meeting_id=?", m.I("id")); err != nil {
					return err
				}
				if err := t.QueryRow("SELECT pos FROM blocks WHERE id=?", after).Scan(&pos); err != nil {
					return err
				}
				next.Float64 = pos + 1
			}
			if next.Valid {
				pos = (pos + next.Float64) / 2
			} else {
				pos++
			}
		} else {
			if item > 0 {
				var n int
				if err := t.QueryRow("SELECT COUNT(*) FROM agenda WHERE id=? AND meeting_id=?", item, m.I("id")).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					item = 0
				}
			}
			if err := t.QueryRow("SELECT COALESCE(MAX(pos),0)+1 FROM blocks WHERE meeting_id=?", m.I("id")).Scan(&pos); err != nil {
				return err
			}
		}
		kind := r.S("kind")
		if !slices.Contains(kinds, kind) {
			kind = "note"
		}
		var err error
		id, err = insert(t, "blocks", Row{"meeting_id": m.I("id"), "workspace_id": m.I("workspace_id"), "agenda_id": item, "pos": pos, "kind": kind, "text": text, "norm": extract.Normal(text), "speaker": r.S("speaker"), "said_at": r.S("said_at"), "source": r.S("source"), "created_by": r.I("created_by"), "updated_by": r.I("created_by"), "created_at": platform.Now(), "updated_at": platform.Now()})
		if err != nil {
			return err
		}
		return s.suggest(t, m, id)
	})
	return id, err
}

// saveLine stores new text when the writer has seen the current version of the line.
func (s *service) saveLine(m Row, id, version, by int64, text string) (int64, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r", ""))
	if len([]rune(text)) > longest {
		return 0, platform.UserError("This line is too long. Split it into several lines.")
	}
	clash := Clash{}
	err := s.tx(func(t *sql.Tx) error {
		var old string
		if err := t.QueryRow("SELECT text,version,updated_by FROM blocks WHERE id=? AND meeting_id=?", id, m.I("id")).Scan(&old, &clash.Version, &clash.By); errors.Is(err, sql.ErrNoRows) {
			return platform.UserError("This line was removed by somebody else.")
		} else if err != nil {
			return err
		}
		if old == text {
			version = clash.Version - 1 // the same text twice changes nothing
			return nil
		}
		if clash.Version != version {
			clash.Text = old
			return clash
		}
		if err := bump(t, m.I("id")); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE blocks SET text=?,norm=?,version=version+1,updated_by=?,updated_at=? WHERE id=?", text, extract.Normal(text), by, platform.Now(), id); err != nil {
			return err
		}
		return s.suggest(t, m, id)
	})
	return version + 1, err
}

// markLine sets what a line is. Marking a line as a task offers a filled-in task to confirm.
func (s *service) markLine(m Row, id int64, kind string) error {
	if !slices.Contains(kinds, kind) {
		return platform.UserError("Choose what this line is.")
	}
	return s.tx(func(t *sql.Tx) error {
		if err := bump(t, m.I("id")); err != nil {
			return err
		}
		ok, err := changed(t, "UPDATE blocks SET kind=?,updated_at=? WHERE id=? AND meeting_id=?", kind, platform.Now(), id, m.I("id"))
		if err != nil {
			return err
		}
		if !ok {
			return platform.ErrNotFound
		}
		if kind == "note" {
			_, err = t.Exec("UPDATE suggestions SET status='dismissed' WHERE block_id=? AND status='open'", id)
			return err
		}
		if _, err := t.Exec("DELETE FROM suggestions WHERE block_id=? AND status='dismissed'", id); err != nil {
			return err
		}
		return s.suggest(t, m, id)
	})
}

// suggest reads one line with the built-in rules and keeps what it found for a person to confirm.
func (s *service) suggest(t *sql.Tx, m Row, id int64) error {
	var text, speaker, kind, source string
	var author int64
	if err := t.QueryRow("SELECT text,speaker,kind,source,created_by FROM blocks WHERE id=?", id).Scan(&text, &speaker, &kind, &source, &author); err != nil {
		return err
	}
	if source != "" {
		author = 0 // whoever imported a text did not say it
	}
	if _, err := t.Exec("DELETE FROM suggestions WHERE block_id=? AND status='open'", id); err != nil {
		return err
	}
	rows, err := s.castTx(t, m.I("workspace_id"))
	if err != nil {
		return err
	}
	day := local(m.I("starts_at"))
	found := extract.Read(extract.Line{Text: text, Speaker: speaker, Author: author}, day, rows)
	if kind == extract.Action && !slices.ContainsFunc(found, func(i extract.Item) bool { return i.Kind == extract.Action }) {
		// marked by hand: offer what can be read from the line
		found = append(found, extract.Read(extract.Line{Text: "Action: " + text, Speaker: speaker, Author: author}, day, rows)...)
	}
	for _, it := range found {
		if it.Kind == kind && kind != extract.Action || kind != "note" && it.Kind != extract.Action {
			continue // the person who marked the line has decided
		}
		if it.Kind == extract.Action {
			var n int
			if err := t.QueryRow("SELECT COUNT(*) FROM tasks WHERE block_id=?", id).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				continue
			}
		}
		if _, err := t.Exec("INSERT INTO suggestions(workspace_id,meeting_id,block_id,kind,title,owner_id,due,due_words,why) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", m.I("workspace_id"), m.I("id"), id, it.Kind, it.Title, it.Owner, it.Due, it.DueWords, it.Why); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) castTx(t *sql.Tx, ws int64) ([]extract.Person, error) {
	rows, err := t.Query("SELECT u.id,u.name,COALESCE(p.names,'') FROM members m JOIN users u ON u.id=m.user_id LEFT JOIN profiles p ON p.workspace_id=m.workspace_id AND p.user_id=u.id WHERE m.workspace_id=? ORDER BY u.id", ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Row{}
	for rows.Next() {
		var id int64
		var name, names string
		if err := rows.Scan(&id, &name, &names); err != nil {
			return nil, err
		}
		out = append(out, Row{"id": id, "name": name, "names": names})
	}
	return cast(out), rows.Err()
}

// Section is an agenda item with its lines. The first section has no item.
type Section struct {
	Item  Row
	Lines []Row
}

// sections groups the lines of a meeting under its agenda and adds tasks and findings to them.
func (s *service) sections(m Row, items []Row) ([]Section, error) {
	id := m.I("id")
	bs, err := s.a.DB.All("SELECT * FROM blocks WHERE meeting_id=? ORDER BY pos,id", id)
	if err != nil {
		return nil, err
	}
	fs, err := s.a.DB.All("SELECT * FROM suggestions WHERE meeting_id=? AND status='open' ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	ts, err := s.a.DB.All("SELECT * FROM tasks WHERE meeting_id=? AND block_id>0 ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	found, tasks := map[int64][]Row{}, map[int64][]Row{}
	for _, f := range fs {
		found[f.I("block_id")] = append(found[f.I("block_id")], f)
	}
	for _, t := range ts {
		tasks[t.I("block_id")] = append(tasks[t.I("block_id")], t)
	}
	out := []Section{{Item: Row{"id": int64(0)}}}
	at := map[int64]int{0: 0}
	for _, it := range items {
		at[it.I("id")] = len(out)
		out = append(out, Section{Item: it})
	}
	for _, b := range bs {
		b["found"], b["tasks"] = found[b.I("id")], tasks[b.I("id")]
		sig := fmt.Sprint(b["kind"], b["version"], "|")
		for _, f := range found[b.I("id")] {
			sig += fmt.Sprint(f["id"], f["title"], f["owner_id"], f["due"])
		}
		for _, t := range tasks[b.I("id")] {
			sig += fmt.Sprint(t["id"], t["status"], t["owner_id"], t["due"])
		}
		b["sig"] = platform.Hash(sig)[:12]
		i := at[b.I("agenda_id")]
		out[i].Lines = append(out[i].Lines, b)
	}
	if len(items) > 0 { // lines without an item belong at the end
		out = append(out[1:], out[0])
	}
	return out, nil
}

// clock starts, stops or switches the timer. The time of the item that ran is added to it.
func (s *service) clock(m Row, item int64, at int64) error {
	return s.tx(func(t *sql.Tx) error {
		if err := bump(t, m.I("id")); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE agenda SET spent=spent+MAX(0,?2-(SELECT item_since FROM meetings WHERE id=?1)) WHERE meeting_id=?1 AND id=(SELECT item_id FROM meetings WHERE id=?1)", m.I("id"), at); err != nil {
			return err
		}
		since := at
		if item == 0 {
			since = 0
		}
		_, err := t.Exec("UPDATE meetings SET item_id=?,item_since=? WHERE id=?", item, since, m.I("id"))
		return err
	})
}

// start opens the meeting and takes the open tasks of the series along.
func (s *service) start(m Row, by int64) error {
	err := s.tx(func(t *sql.Tx) error {
		ok, err := changed(t, "UPDATE meetings SET status='live',started_at=?,rev=rev+1 WHERE id=? AND status='planned'", platform.Now(), m.I("id"))
		if err != nil || !ok {
			return err
		}
		if m.I("series_id") > 0 {
			if _, err := t.Exec("INSERT OR IGNORE INTO carried(meeting_id,task_id,workspace_id) SELECT ?,t.id,t.workspace_id FROM tasks t JOIN meetings o ON o.id=t.meeting_id WHERE t.series_id=? AND t.status IN('open','doing') AND o.starts_at<?", m.I("id"), m.I("series_id"), m.I("starts_at")); err != nil {
				return err
			}
		}
		_, err = t.Exec("UPDATE attendees SET present='present' WHERE meeting_id=? AND user_id=? AND present=''", m.I("id"), by)
		return err
	})
	return err
}

// finish closes the meeting. Empty lines go, and whoever was not marked counts as absent.
func (s *service) finish(m Row) (bool, error) {
	if err := s.clock(m, 0, platform.Now()); err != nil {
		return false, err
	}
	done := false
	err := s.tx(func(t *sql.Tx) error {
		var err error
		if done, err = changed(t, "UPDATE meetings SET status='done',ended_at=?,rev=rev+1 WHERE id=? AND status='live'", platform.Now(), m.I("id")); err != nil || !done {
			return err
		}
		if _, err := t.Exec("DELETE FROM blocks WHERE meeting_id=? AND text=''", m.I("id")); err != nil {
			return err
		}
		_, err = t.Exec("UPDATE attendees SET present='absent' WHERE meeting_id=? AND present=''", m.I("id"))
		return err
	})
	return done, err
}

func (s *service) roomRoutes() {
	a := s.a
	a.Member("GET /app/meetings/{id}/room", "viewer", func(c *ctx) error {
		d, err := s.frame(c, "room")
		if err != nil {
			return err
		}
		m := d["M"].(Row)
		if d["Sections"], err = s.sections(m, d["Agenda"].([]Row)); err != nil {
			return err
		}
		if d["Carried"], err = s.carriedFor(look(c), m); err != nil {
			return err
		}
		if d["Team"], err = s.people(c.WSID()); err != nil {
			return err
		}
		d["Here"], d["Kinds"] = s.guests.here(m.I("id")), kinds
		return c.Render("room", d)
	})
	a.Member("GET /app/meetings/{id}/live", "viewer", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		id := m.I("id")
		s.guests.move(id, c.UID(), 1)
		s.touch(id)
		defer func() { s.guests.move(id, c.UID(), -1); s.touch(id) }()
		a.Hub.Stream(c.W, c.R, fmt.Sprintf("meeting:%d", id))
		return nil
	})
	// in answers scripts with JSON and everybody else with the room page
	in := func(pattern, min string, h func(*ctx, Row) (Row, error)) {
		a.Member(pattern, min, func(c *ctx) error {
			m, err := s.meeting(look(c), c.ID("id"))
			var out Row
			if err == nil {
				out, err = h(c, m)
			}
			if c.R.Header.Get("X-Room") == "" {
				if clash := (Clash{}); errors.As(err, &clash) {
					err = platform.UserError("Somebody else changed this line. Read it and save again.")
				}
				if err != nil {
					return err
				}
				return c.Go(href(m, "/room"), "")
			}
			var ue platform.UserError
			var clash Clash
			switch {
			case errors.As(err, &clash):
				by, _ := a.DB.One("SELECT name FROM users WHERE id=?", clash.By)
				return c.JSON(409, Row{"text": clash.Text, "version": clash.Version, "by": by.S("name")})
			case errors.As(err, &ue):
				return c.JSON(422, Row{"error": c.T(ue.Error())})
			case errors.Is(err, platform.ErrNotFound):
				return c.JSON(404, Row{"error": c.T("Page not found")})
			case errors.Is(err, platform.ErrForbidden):
				return c.JSON(403, Row{"error": c.T("Not allowed")})
			case err != nil:
				return err
			}
			if out == nil {
				out = Row{}
			}
			return c.JSON(200, out)
		})
	}
	in("POST /app/meetings/{id}/blocks", "editor", func(c *ctx, m Row) (Row, error) {
		if c.F("text") == "" && c.F("after") == "" {
			return nil, platform.UserError("Write something first.")
		}
		id, err := s.addLine(m, Row{"text": c.F("text"), "kind": c.F("kind"), "agenda_id": Row{"n": c.F("agenda")}.I("n"), "created_by": c.UID()}, Row{"n": c.F("after")}.I("n"))
		if err != nil {
			return nil, err
		}
		s.touch(m.I("id"))
		return Row{"id": id, "version": 1}, nil
	})
	in("POST /app/meetings/{id}/blocks/{b}", "editor", func(c *ctx, m Row) (Row, error) {
		n, err := s.saveLine(m, c.ID("b"), Row{"n": c.F("version")}.I("n"), c.UID(), c.F("text"))
		if err != nil {
			return nil, err
		}
		s.touch(m.I("id"))
		return Row{"version": n}, nil
	})
	in("POST /app/meetings/{id}/blocks/{b}/mark", "editor", func(c *ctx, m Row) (Row, error) {
		if err := s.markLine(m, c.ID("b"), c.F("kind")); err != nil {
			return nil, err
		}
		s.touch(m.I("id"))
		return nil, nil
	})
	in("POST /app/meetings/{id}/blocks/{b}/delete", "editor", func(c *ctx, m Row) (Row, error) {
		err := s.tx(func(t *sql.Tx) error {
			if err := bump(t, m.I("id")); err != nil {
				return err
			}
			// with a version, the line goes only when nobody has changed it since
			q, args := "DELETE FROM blocks WHERE id=? AND meeting_id=?", []any{c.ID("b"), m.I("id")}
			if v := c.F("version"); v != "" {
				q, args = q+" AND version=?", append(args, v)
			}
			ok, err := changed(t, q, args...)
			if err == nil && !ok {
				err = platform.UserError("This line was changed by somebody else, so it stays.")
			}
			if err != nil {
				return err
			}
			_, err = t.Exec("UPDATE tasks SET block_id=0 WHERE block_id=?", c.ID("b"))
			return err
		})
		if err != nil {
			return nil, err
		}
		s.touch(m.I("id"))
		return nil, nil
	})
	in("POST /app/meetings/{id}/typing", "editor", func(c *ctx, m Row) (Row, error) {
		a.Hub.Publish(fmt.Sprintf("meeting:%d", m.I("id")), "typing", Row{"block": Row{"n": c.F("block")}.I("n"), "user": c.UID(), "name": c.User.S("name")})
		return nil, nil
	})
	in("POST /app/meetings/{id}/timer", "editor", func(c *ctx, m Row) (Row, error) {
		if m.S("status") != "live" {
			return nil, platform.UserError("Start the meeting first.")
		}
		item := Row{"n": c.F("item")}.I("n")
		if item > 0 && a.DB.Int("SELECT COUNT(*) FROM agenda WHERE id=? AND meeting_id=?", item, m.I("id")) == 0 {
			return nil, platform.ErrNotFound
		}
		defer s.touch(m.I("id"))
		return nil, s.clock(m, item, platform.Now())
	})
	in("POST /app/meetings/{id}/present", "editor", func(c *ctx, m Row) (Row, error) {
		if !oneOf(c.F("present"), "", "present", "late", "absent") {
			return nil, platform.UserError("Choose a valid answer.")
		}
		defer s.touch(m.I("id"))
		return nil, s.tx(func(t *sql.Tx) error {
			if err := bump(t, m.I("id")); err != nil {
				return err
			}
			_, err := t.Exec("UPDATE attendees SET present=? WHERE id=? AND meeting_id=?", c.F("present"), c.F("person"), m.I("id"))
			return err
		})
	})
	in("POST /app/meetings/{id}/start", "editor", func(c *ctx, m Row) (Row, error) {
		if err := s.start(m, c.UID()); err != nil {
			return nil, err
		}
		c.Audit("meeting.start", m.S("title"))
		s.touch(m.I("id"))
		s.tell(c.WSID(), "meetings")
		return nil, nil
	})
	a.Member("POST /app/meetings/{id}/finish", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		done, err := s.finish(m)
		if err != nil {
			return err
		}
		if done {
			c.Audit("meeting.finish", m.S("title"))
			if m.I("chair_id") != c.UID() {
				a.Notify(m.I("chair_id"), "Minutes to approve: "+m.S("title"), href(m, "/minutes"))
			}
		}
		s.touch(m.I("id"))
		s.tell(c.WSID(), "meetings")
		if a.DB.Int("SELECT COUNT(*) FROM suggestions WHERE meeting_id=? AND status='open'", m.I("id")) > 0 {
			return c.Go(href(m, "/review"), "The meeting is over. Look through what was found in the notes.")
		}
		return c.Go(href(m, "/minutes"), "The meeting is over.")
	})
}

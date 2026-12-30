package app

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

const dayForm = "2006-01-02"

const schema = `
CREATE TABLE IF NOT EXISTS profiles(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, names TEXT NOT NULL DEFAULT '', feed_token TEXT NOT NULL DEFAULT '', feed_hash TEXT NOT NULL DEFAULT '', PRIMARY KEY(workspace_id,user_id));
CREATE UNIQUE INDEX IF NOT EXISTS ix_profiles_feed ON profiles(feed_hash) WHERE feed_hash<>'';
CREATE TABLE IF NOT EXISTS series(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, rule TEXT NOT NULL, first INTEGER NOT NULL, until TEXT NOT NULL DEFAULT '', made INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS meetings(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, series_id INTEGER NOT NULL DEFAULT 0, title TEXT NOT NULL, goal TEXT NOT NULL DEFAULT '', starts_at INTEGER NOT NULL, minutes INTEGER NOT NULL DEFAULT 60, place TEXT NOT NULL DEFAULT '', link TEXT NOT NULL DEFAULT '', lang TEXT NOT NULL DEFAULT 'bn', chair_id INTEGER NOT NULL DEFAULT 0, private INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'planned', started_at INTEGER NOT NULL DEFAULT 0, ended_at INTEGER NOT NULL DEFAULT 0, item_id INTEGER NOT NULL DEFAULT 0, item_since INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, min_status TEXT NOT NULL DEFAULT 'draft', min_version INTEGER NOT NULL DEFAULT 0, seq INTEGER NOT NULL DEFAULT 0, reading TEXT NOT NULL DEFAULT '', norm TEXT NOT NULL DEFAULT '', created_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_meetings ON meetings(workspace_id,starts_at);
CREATE INDEX IF NOT EXISTS ix_meetings_series ON meetings(series_id,starts_at);
CREATE TABLE IF NOT EXISTS attendees(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL DEFAULT 0, name TEXT NOT NULL DEFAULT '', email TEXT NOT NULL DEFAULT '', rsvp TEXT NOT NULL DEFAULT '', present TEXT NOT NULL DEFAULT '');
CREATE UNIQUE INDEX IF NOT EXISTS ix_attendees_user ON attendees(meeting_id,user_id) WHERE user_id>0;
CREATE INDEX IF NOT EXISTS ix_attendees ON attendees(meeting_id);
CREATE TABLE IF NOT EXISTS agenda(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, pos INTEGER NOT NULL, title TEXT NOT NULL, minutes INTEGER NOT NULL DEFAULT 10, owner_id INTEGER NOT NULL DEFAULT 0, spent INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_agenda ON agenda(meeting_id,pos);
CREATE TABLE IF NOT EXISTS blocks(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, agenda_id INTEGER NOT NULL DEFAULT 0, pos REAL NOT NULL, kind TEXT NOT NULL DEFAULT 'note', text TEXT NOT NULL, norm TEXT NOT NULL DEFAULT '', version INTEGER NOT NULL DEFAULT 1, said_at TEXT NOT NULL DEFAULT '', speaker TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'open', answer TEXT NOT NULL DEFAULT '', created_by INTEGER NOT NULL DEFAULT 0, updated_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_blocks ON blocks(meeting_id,pos);
CREATE INDEX IF NOT EXISTS ix_blocks_kind ON blocks(workspace_id,kind);
CREATE TABLE IF NOT EXISTS suggestions(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, block_id INTEGER NOT NULL REFERENCES blocks(id) ON DELETE CASCADE, kind TEXT NOT NULL, title TEXT NOT NULL, owner_id INTEGER NOT NULL DEFAULT 0, due TEXT NOT NULL DEFAULT '', due_words TEXT NOT NULL DEFAULT '', why TEXT NOT NULL DEFAULT '', engine TEXT NOT NULL DEFAULT 'rules', status TEXT NOT NULL DEFAULT 'open', UNIQUE(block_id,kind));
CREATE INDEX IF NOT EXISTS ix_suggestions ON suggestions(meeting_id,status);
CREATE TABLE IF NOT EXISTS tasks(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, meeting_id INTEGER NOT NULL DEFAULT 0, series_id INTEGER NOT NULL DEFAULT 0, block_id INTEGER NOT NULL DEFAULT 0, title TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', owner_id INTEGER NOT NULL DEFAULT 0, due TEXT NOT NULL DEFAULT '', priority TEXT NOT NULL DEFAULT 'normal', status TEXT NOT NULL DEFAULT 'open', norm TEXT NOT NULL DEFAULT '', created_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL DEFAULT 0, done_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_tasks ON tasks(workspace_id,status);
CREATE INDEX IF NOT EXISTS ix_tasks_series ON tasks(series_id);
CREATE INDEX IF NOT EXISTS ix_tasks_meeting ON tasks(meeting_id);
CREATE TABLE IF NOT EXISTS task_notes(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, event TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_task_notes ON task_notes(task_id,id);
CREATE TABLE IF NOT EXISTS carried(meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, PRIMARY KEY(meeting_id,task_id));
CREATE INDEX IF NOT EXISTS ix_carried ON carried(task_id);
CREATE TABLE IF NOT EXISTS minutes(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, version INTEGER NOT NULL, data TEXT NOT NULL, approved_by INTEGER NOT NULL, approved_at INTEGER NOT NULL, UNIQUE(meeting_id,version));
CREATE TABLE IF NOT EXISTS shares(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, version INTEGER NOT NULL, token TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, lang TEXT NOT NULL, expires_at INTEGER NOT NULL, views INTEGER NOT NULL DEFAULT 0, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS imports(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, status TEXT NOT NULL, error TEXT NOT NULL DEFAULT '', lines INTEGER NOT NULL DEFAULT 0, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sent(user_id INTEGER NOT NULL, key TEXT NOT NULL, created_at INTEGER NOT NULL, PRIMARY KEY(user_id,key));
`

type service struct {
	a *platform.App
	// mail sends a private message; tests replace it to read what was sent
	mail   func(to, subject, body string)
	guests *lobby
}

// Setup registers modules, pages and background work.
func Setup(bg context.Context, a *platform.App) error {
	s := &service{a: a, mail: a.MailPrivate, guests: newLobby()}
	for _, m := range s.modules() {
		if err := a.AddResource(m); err != nil {
			return err
		}
	}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	// work that a restart interrupted
	if _, err := a.DB.Exec("UPDATE imports SET status='failed',error='The server was restarted. Upload the recording again.' WHERE status='reading'; UPDATE meetings SET reading='' WHERE reading='now'"); err != nil {
		return err
	}
	s.meetingRoutes()
	s.roomRoutes()
	s.reviewRoutes()
	s.taskRoutes()
	s.minutesRoutes()
	s.lookRoutes()
	s.calendarRoutes()
	s.apiRoutes()
	a.Dashboard, a.Home = s.today, samples
	a.Every(bg, time.Minute, func(context.Context) { s.remind(time.Now()) })
	a.Every(bg, time.Hour, func(context.Context) { s.extendAll(time.Now()) })
	return nil
}

// samples shows on the home page what the date rules make of some phrases today.
func samples(*ctx) Row {
	out, at := [][2]string{}, now()
	for _, x := range []string{"আগামী রবিবারের মধ্যে", "next Monday-র মধ্যে", "আগামী সপ্তাহের বুধবার", "১৫ তারিখের মধ্যে", "in ten days", "মাসের শেষে"} {
		if day, _ := extract.Due(x, at); day != "" {
			out = append(out, [2]string{x, day})
		}
	}
	coming, _ := extract.Due("রবিবারের মধ্যে", at)
	return Row{"Reads": out, "Sunday": coming}
}

func (s *service) modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "agenda_templates", Title: "Agenda templates", Singular: "agenda template", Read: "editor", Write: "manager", Order: "name", Desc: "Agendas that you use again and again. Choose one when you schedule a meeting.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "goal", Label: "Goal of the meeting", Type: "text", List: true},
			{Name: "items", Label: "Agenda", Type: "textarea", Required: true, Help: "One item per line. Add the minutes after a bar: Sales of last week | 10"},
		}, Check: func(_ *ctx, r Row) error {
			if v, set := r["items"]; set && len(parseAgenda(fmt.Sprint(v))) == 0 {
				return platform.UserError("Add at least one agenda item.")
			}
			return nil
		}},
		{Key: "word_pairs", Title: "Word pairs", Singular: "word pair", Read: "editor", Order: "bangla", Desc: "Words that mean the same in Bangla and English. Search for one of them and you find both.", Fields: []platform.Field{
			{Name: "bangla", Label: "Bangla", Type: "text", Required: true, List: true},
			{Name: "english", Label: "English", Type: "text", Required: true, List: true},
		}},
	}
}

func (s *service) tx(fn func(*sql.Tx) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	if err := fn(t); err != nil {
		_ = t.Rollback()
		return err
	}
	return t.Commit()
}

// insert adds a record inside of a transaction. Column names come from code.
func insert(t *sql.Tx, table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := t.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// changed runs a statement and reports whether it touched a record.
func changed(t *sql.Tx, q string, args ...any) (bool, error) {
	res, err := t.Exec(q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// view is who looks. What a person can see of meetings and tasks is decided here and nowhere else.
type view struct {
	ws, uid int64
	role    string
}

func look(c *ctx) view {
	v := view{ws: c.WSID(), uid: c.UID(), role: c.Role}
	if c.Member != "" {
		v.role = c.Member // an API key sees what the person who made it sees
	}
	return v
}

// meetings is the SQL condition for the meetings (alias m) that this person may see.
//   - a guest sees the meetings they were invited to
//   - members and organisers also see every meeting that is open to the team
//   - the owner sees all
func (v view) meetings() string {
	in := fmt.Sprintf("EXISTS(SELECT 1 FROM attendees x WHERE x.meeting_id=m.id AND x.user_id=%d)", v.uid)
	switch v.role {
	case "owner":
		return fmt.Sprintf("m.workspace_id=%d", v.ws)
	case "manager", "editor":
		return fmt.Sprintf("m.workspace_id=%d AND (m.private=0 OR m.created_by=%d OR m.chair_id=%d OR %s)", v.ws, v.uid, v.uid, in)
	}
	return fmt.Sprintf("m.workspace_id=%d AND %s", v.ws, in)
}

// tasks is the SQL condition for the tasks (alias t) that this person may see: their own,
// those of the meetings they see and, except for guests, those without a meeting.
func (v view) tasks() string {
	if v.role == "owner" {
		return fmt.Sprintf("t.workspace_id=%d", v.ws)
	}
	free := ""
	if v.role == "manager" || v.role == "editor" {
		free = fmt.Sprintf("t.meeting_id=0 OR t.created_by=%d OR ", v.uid)
	}
	return fmt.Sprintf("t.workspace_id=%d AND (%st.owner_id=%d OR EXISTS(SELECT 1 FROM meetings m WHERE m.id=t.meeting_id AND %s))", v.ws, free, v.uid, v.meetings())
}

// meeting loads one meeting that the person may see.
func (s *service) meeting(v view, id int64) (Row, error) {
	m, err := s.a.DB.One("SELECT m.* FROM meetings m WHERE m.id=? AND "+v.meetings(), id)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, platform.ErrNotFound
	}
	return m, nil
}

func (s *service) task(v view, id int64) (Row, error) {
	t, err := s.a.DB.One("SELECT t.* FROM tasks t WHERE t.id=? AND "+v.tasks(), id)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, platform.ErrNotFound
	}
	return t, nil
}

// leads reports whether the person runs this meeting: an organiser, the owner or its chair.
func leads(c *ctx, m Row) bool {
	return c.Can("manager") || c.Can("editor") && m.I("chair_id") == c.UID()
}

// approves reports whether the person can approve the minutes: the chair, or the owner in their place.
func approves(c *ctx, m Row) bool {
	return c.Can("owner") || c.Can("editor") && m.I("chair_id") == c.UID()
}

// people lists the members of a workspace with their other names.
func (s *service) people(ws int64) ([]Row, error) {
	return s.a.DB.All("SELECT u.id,u.name,u.email,m.role,COALESCE(p.names,'') AS names FROM members m JOIN users u ON u.id=m.user_id LEFT JOIN profiles p ON p.workspace_id=m.workspace_id AND p.user_id=u.id WHERE m.workspace_id=? ORDER BY u.name", ws)
}

func (s *service) isMember(ws, uid int64) bool {
	return s.a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=?", ws, uid) > 0
}

// names maps everybody who appears in a workspace, also those who left.
func (s *service) names(ws int64) map[int64]string {
	rs, _ := s.a.DB.All("SELECT id,name FROM users WHERE id IN (SELECT user_id FROM members WHERE workspace_id=?1 UNION SELECT user_id FROM attendees WHERE workspace_id=?1 UNION SELECT owner_id FROM tasks WHERE workspace_id=?1 UNION SELECT created_by FROM blocks WHERE workspace_id=?1 UNION SELECT user_id FROM task_notes WHERE workspace_id=?1 UNION SELECT approved_by FROM minutes WHERE workspace_id=?1)", ws)
	m := map[int64]string{}
	for _, r := range rs {
		m[r.I("id")] = r.S("name")
	}
	return m
}

// cast turns members into the persons that the reading rules know.
func cast(ps []Row) []extract.Person {
	out := []extract.Person{}
	for _, p := range ps {
		n := []string{p.S("name")}
		for _, x := range strings.FieldsFunc(p.S("names"), func(r rune) bool { return r == ',' || r == '\n' || r == ';' || r == '،' }) {
			if x = strings.TrimSpace(x); x != "" {
				n = append(n, x)
			}
		}
		out = append(out, extract.Person{ID: p.I("id"), Names: n})
	}
	return out
}

// tell makes open pages of the workspace load a part again. It carries no content,
// because the pages of guests listen as well.
func (s *service) tell(ws int64, what string) {
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", ws), what, Row{})
}

// touch tells the people in a meeting room that something changed.
func (s *service) touch(meeting int64) {
	s.a.Hub.Publish(fmt.Sprintf("meeting:%d", meeting), "room", Row{})
}

// bump raises the revision of a meeting whose minutes are open and fails when they are approved.
// Every change of the notes goes through here, inside of its transaction.
func bump(t *sql.Tx, meeting int64) error {
	ok, err := changed(t, "UPDATE meetings SET rev=rev+1 WHERE id=? AND min_status='draft' AND status<>'cancelled'", meeting)
	if err == nil && !ok {
		err = locked
	}
	return err
}

const locked = platform.UserError("The minutes of this meeting are approved, so the notes are locked. The chair can reopen them.")

func now() time.Time { return time.Now().In(platform.Zone) }

func today() string { return now().Format(dayForm) }

func local(unix int64) time.Time { return time.Unix(unix, 0).In(platform.Zone) }

func isDay(s string) bool { _, err := time.Parse(dayForm, s); return err == nil }

func addDays(day string, n int) string {
	t, err := time.Parse(dayForm, day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, n).Format(dayForm)
}

// sunday is the first day of the working week that holds the day.
func sunday(day string) string {
	t, err := time.Parse(dayForm, day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, -int(t.Weekday())).Format(dayForm)
}

// midnight is the start of a day in the time zone of the installation.
func midnight(day string) int64 {
	t, _ := time.ParseInLocation(dayForm, day, platform.Zone)
	return t.Unix()
}

// Item is one line of an agenda text.
type Item struct {
	Title   string
	Minutes int64
}

var agendaRe = regexp.MustCompile(`^(.*?)\s*(?:\|\s*([0-9]{1,3})\s*(?:min|minutes|m|মিনিট|মি)?|[-–(]?\s*([0-9]{1,3})\s*(?:min|minutes|মিনিট)\)?)\s*\.?$`)

// parseAgenda reads "Sales of last week | 10" or "বাজেট ১৫ মিনিট", one item per line.
func parseAgenda(text string) []Item {
	out := []Item{}
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-*•"))
		if l == "" || len(out) == 40 {
			continue
		}
		it := Item{Title: l, Minutes: 10}
		if m := agendaRe.FindStringSubmatch(western.Replace(l)); m != nil && strings.TrimSpace(m[1]) != "" {
			it.Title = strings.TrimSpace(string([]rune(l)[:len([]rune(m[1]))]))
			it.Minutes = min(480, max(1, Row{"n": m[2] + m[3]}.I("n")))
		}
		it.Title = platform.Trunc(160, it.Title)
		out = append(out, it)
	}
	return out
}

var western = strings.NewReplacer("০", "0", "১", "1", "২", "2", "৩", "3", "৪", "4", "৫", "5", "৬", "6", "৭", "7", "৮", "8", "৯", "9")

func oneOf(v string, allowed ...string) bool { return slices.Contains(allowed, v) }

func cleanDay(c *ctx, name string) (string, error) {
	v := western.Replace(c.F(name))
	if v != "" && !isDay(v) {
		return "", platform.UserError("Enter a valid date.")
	}
	return v, nil
}

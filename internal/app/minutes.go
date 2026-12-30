package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

// Doc is the content of the minutes. An approved version is stored in this form and never changes.
type Doc struct {
	Title, Goal, Place string
	Workspace, Chair   string
	Start, End         int64
	Planned            int64
	People             []DocPerson
	Parts              []DocPart
	Decisions          []string
	Tasks, Carried     []DocTask
	Questions          []DocQuestion
	Next               int64
	Version            int64
	ApprovedBy         string
	ApprovedAt         int64
}

// DocPerson is one invited person.
type DocPerson struct{ Name, Present string }

// DocPart is an agenda item with its lines.
type DocPart struct {
	Title          string
	Minutes, Spent int64
	Lines          []DocLine
}

// DocLine is one line of the notes.
type DocLine struct{ Kind, Speaker, Text string }

// DocTask is a task as it was when the minutes were made.
type DocTask struct{ Title, Owner, Due, Status string }

// DocQuestion is an open question, with its answer when there is one.
type DocQuestion struct{ Text, Answer string }

// draft builds the minutes from the notes as they are now.
func (s *service) draft(m Row) (Doc, error) {
	db, id := s.a.DB, m.I("id")
	w, err := db.One("SELECT name FROM workspaces WHERE id=?", m.I("workspace_id"))
	if err != nil {
		return Doc{}, err
	}
	names := s.names(m.I("workspace_id"))
	d := Doc{Title: m.S("title"), Goal: m.S("goal"), Place: m.S("place"), Workspace: w.S("name"), Chair: names[m.I("chair_id")], Start: m.I("starts_at"), End: m.I("ended_at"), Planned: m.I("minutes")}
	if m.I("started_at") > 0 {
		d.Start = m.I("started_at")
	}
	xs, err := s.attendees(id)
	if err != nil {
		return d, err
	}
	for _, x := range xs {
		d.People = append(d.People, DocPerson{x.S("name"), x.S("present")})
	}
	items, err := s.agenda(id)
	if err != nil {
		return d, err
	}
	parts, err := s.sections(m, items)
	if err != nil {
		return d, err
	}
	for _, p := range parts {
		out := DocPart{Title: p.Item.S("title"), Minutes: p.Item.I("minutes"), Spent: p.Item.I("spent")}
		for _, b := range p.Lines {
			if b.S("text") == "" {
				continue
			}
			out.Lines = append(out.Lines, DocLine{b.S("kind"), b.S("speaker"), b.S("text")})
			switch b.S("kind") {
			case extract.Decision:
				d.Decisions = append(d.Decisions, b.S("text"))
			case extract.Question:
				d.Questions = append(d.Questions, DocQuestion{b.S("text"), b.S("answer")})
			}
		}
		if out.Title != "" || len(out.Lines) > 0 {
			d.Parts = append(d.Parts, out)
		}
	}
	list := func(q string) ([]DocTask, error) {
		rs, err := db.All(q, id)
		out := []DocTask{}
		for _, t := range rs {
			out = append(out, DocTask{t.S("title"), names[t.I("owner_id")], t.S("due"), t.S("status")})
		}
		return out, err
	}
	if d.Tasks, err = list("SELECT * FROM tasks WHERE meeting_id=? AND status<>'dropped' ORDER BY due='',due,id"); err != nil {
		return d, err
	}
	if d.Carried, err = list("SELECT t.* FROM tasks t JOIN carried k ON k.task_id=t.id WHERE k.meeting_id=? ORDER BY t.due='',t.due,t.id"); err != nil {
		return d, err
	}
	if m.I("series_id") > 0 {
		d.Next = db.Int("SELECT MIN(starts_at) FROM meetings WHERE series_id=? AND starts_at>? AND status='planned'", m.I("series_id"), m.I("starts_at"))
	}
	return d, nil
}

// approve locks the notes and stores the minutes as a new version. It fails when anything
// changed after the chair opened the page.
func (s *service) approve(m Row, by, rev int64) (int64, error) {
	if m.S("status") != "done" {
		return 0, platform.UserError("Finish the meeting before you approve the minutes.")
	}
	if m.I("rev") != rev {
		return 0, stale
	}
	d, err := s.draft(m)
	if err != nil {
		return 0, err
	}
	u, err := s.a.DB.One("SELECT name FROM users WHERE id=?", by)
	if err != nil {
		return 0, err
	}
	d.Version, d.ApprovedBy, d.ApprovedAt = m.I("min_version")+1, u.S("name"), platform.Now()
	b, err := json.Marshal(d)
	if err != nil {
		return 0, err
	}
	return d.Version, s.tx(func(t *sql.Tx) error {
		// every change raises rev, so an equal rev means that the document above is complete
		ok, err := changed(t, "UPDATE meetings SET min_status='approved',min_version=? WHERE id=? AND rev=? AND min_status='draft' AND status='done'", d.Version, m.I("id"), rev)
		if err != nil {
			return err
		}
		if !ok {
			return stale
		}
		_, err = insert(t, "minutes", Row{"meeting_id": m.I("id"), "workspace_id": m.I("workspace_id"), "version": d.Version, "data": string(b), "approved_by": by, "approved_at": d.ApprovedAt})
		return err
	})
}

const stale = platform.UserError("The notes changed after you opened this page. Read them again before you approve.")

func (s *service) version(m Row, n int64) (Doc, error) {
	r, err := s.a.DB.One("SELECT data FROM minutes WHERE meeting_id=? AND version=?", m.I("id"), n)
	d := Doc{}
	if err != nil {
		return d, err
	}
	if r == nil {
		return d, platform.ErrNotFound
	}
	return d, json.Unmarshal([]byte(r.S("data")), &d)
}

// chat writes the minutes as text with *bold* headings, as WhatsApp and similar apps show them.
func (s *service) chat(lang string, d Doc) string {
	t := func(k string, args ...any) string { return s.a.Dict.T(lang, k, args...) }
	at := local(d.Start)
	var b strings.Builder
	line := func(f string, args ...any) { fmt.Fprintf(&b, f+"\n", args...) }
	line("*%s*", d.Title)
	line("%s", platform.FormatTime(lang, at, "long")+", "+platform.FormatTime(lang, at, "clock"))
	here := []string{}
	for _, p := range d.People {
		if p.Present == "present" || p.Present == "late" {
			here = append(here, p.Name)
		}
	}
	if len(here) > 0 {
		line("%s: %s", t("Present"), strings.Join(here, ", "))
	}
	part := func(title string, ls []string) {
		if len(ls) == 0 {
			return
		}
		line("\n*%s*", t(title))
		for i, l := range ls {
			line("%s. %s", platform.Digits(lang, i+1), l)
		}
	}
	tasks := func(ts []DocTask) []string {
		out := []string{}
		for _, x := range ts {
			l := x.Title
			if x.Owner != "" {
				l += " – " + x.Owner
			}
			if x.Due != "" {
				l += ", " + t("by %s", platform.DayText(lang, x.Due, "day"))
			}
			if x.Status == "done" {
				l += " (" + t("Done") + ")"
			}
			out = append(out, l)
		}
		return out
	}
	part("Decisions", d.Decisions)
	part("Tasks", tasks(d.Tasks))
	part("Tasks from earlier meetings", tasks(d.Carried))
	qs := []string{}
	for _, q := range d.Questions {
		if q.Answer == "" {
			qs = append(qs, q.Text)
		}
	}
	part("Open questions", qs)
	if d.Next > 0 {
		line("\n%s: %s", t("Next meeting"), platform.FormatTime(lang, local(d.Next), "day")+", "+platform.FormatTime(lang, local(d.Next), "clock"))
	}
	if d.Version > 0 {
		line("\n%s", t("Approved by %s", d.ApprovedBy))
	} else {
		line("\n%s", t("Draft, not approved yet"))
	}
	return strings.TrimSpace(b.String())
}

// docLang is the language of the headings: the one asked for, else that of the meeting.
func docLang(c *ctx, m Row) string {
	if l := c.F("doc"); slices.Contains(platform.Langs, l) {
		return l
	}
	return m.S("lang")
}

func (s *service) share(m Row, by, version, days int64, lang string) (string, error) {
	tok := platform.Token(24)
	_, err := s.a.DB.Insert("shares", Row{"meeting_id": m.I("id"), "workspace_id": m.I("workspace_id"), "version": version, "token": s.a.Seal(tok), "hash": platform.Hash(tok), "lang": lang, "expires_at": platform.Now() + days*86400, "created_by": by, "created_at": platform.Now()})
	return tok, err
}

func (s *service) minutesRoutes() {
	a := s.a
	a.Member("GET /app/meetings/{id}/minutes", "viewer", func(c *ctx) error {
		d, err := s.frame(c, "minutes")
		if err != nil {
			return err
		}
		m := d["M"].(Row)
		vs, err := a.DB.All("SELECT version,approved_by,approved_at FROM minutes WHERE meeting_id=? ORDER BY version DESC", m.I("id"))
		if err != nil {
			return err
		}
		show := Row{"n": c.F("version")}.I("n")
		if show == 0 && m.S("min_status") == "approved" {
			show = m.I("min_version")
		}
		var doc Doc
		if show > 0 {
			doc, err = s.version(m, show)
		} else {
			doc, err = s.draft(m)
		}
		if err != nil {
			return err
		}
		l := docLang(c, m)
		html, err := a.Part(l, "doc", doc)
		if err != nil {
			return err
		}
		d["Doc"], d["DocLang"], d["Versions"], d["Shown"], d["Chat"] = html, l, vs, show, s.chat(l, doc)
		if d["Leads"] == true {
			sh, err := a.DB.All("SELECT * FROM shares WHERE meeting_id=? AND expires_at>? ORDER BY id DESC", m.I("id"), platform.Now())
			if err != nil {
				return err
			}
			for _, x := range sh {
				x["url"] = a.Cfg.BaseURL + "/m/" + a.Open(x.S("token"))
			}
			d["Shares"] = sh
		}
		if d["Team"], err = s.people(c.WSID()); err != nil {
			return err
		}
		d["Mail"], d["NextVersion"] = a.Cfg.SMTPHost != "", m.I("min_version")+1
		return c.Render("minutes", d)
	})
	a.Member("GET /app/meetings/{id}/minutes.txt", "viewer", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		var d Doc
		if m.S("min_status") == "approved" {
			d, err = s.version(m, m.I("min_version"))
		} else {
			d, err = s.draft(m)
		}
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, err = c.W.Write([]byte(s.chat(docLang(c, m), d) + "\n"))
		return err
	})
	act := func(pattern string, h func(*ctx, Row) (string, error)) {
		a.Member(pattern, "editor", func(c *ctx) error {
			m, err := s.meeting(look(c), c.ID("id"))
			if err != nil {
				return err
			}
			msg, err := h(c, m)
			if err != nil {
				return err
			}
			return c.Go(href(m, "/minutes"), msg)
		})
	}
	act("POST /app/meetings/{id}/minutes/approve", func(c *ctx, m Row) (string, error) {
		if !approves(c, m) {
			return "", platform.UserError("Only the chair of this meeting or the owner can approve the minutes.")
		}
		n, err := s.approve(m, c.UID(), Row{"n": c.F("rev")}.I("n"))
		if err != nil {
			return "", err
		}
		c.Audit("minutes.approve", fmt.Sprintf("%s, version %d", m.S("title"), n))
		xs, _ := s.attendees(m.I("id"))
		for _, x := range xs {
			if x.S("role") != "" && x.I("user_id") != c.UID() {
				a.Notify(x.I("user_id"), "Minutes approved: "+m.S("title"), href(m, "/minutes"))
			}
		}
		s.touch(m.I("id"))
		s.tell(c.WSID(), "meetings")
		return "The minutes are approved and locked.", nil
	})
	act("POST /app/meetings/{id}/minutes/reopen", func(c *ctx, m Row) (string, error) {
		if !approves(c, m) {
			return "", platform.UserError("Only the chair of this meeting or the owner can reopen the minutes.")
		}
		if _, err := a.DB.Run("UPDATE meetings SET min_status='draft',rev=rev+1 WHERE id=? AND min_status='approved'", m.I("id")); err != nil {
			return "", err
		}
		c.Audit("minutes.reopen", m.S("title"))
		s.touch(m.I("id"))
		return "The notes are open again. The approved version stays in the list.", nil
	})
	act("POST /app/meetings/{id}/minutes/share", func(c *ctx, m Row) (string, error) {
		if !leads(c, m) {
			return "", platform.ErrForbidden
		}
		if m.S("min_status") != "approved" {
			return "", platform.UserError("Only approved minutes can be shared.")
		}
		days := Row{"n": c.F("days")}.I("n")
		if !slices.Contains([]int64{1, 7, 30}, days) {
			return "", platform.UserError("Choose how long the link works.")
		}
		if _, err := s.share(m, c.UID(), m.I("min_version"), days, docLang(c, m)); err != nil {
			return "", err
		}
		c.Audit("minutes.share", m.S("title"))
		return "The link is ready. Whoever has it can read these minutes until it expires.", nil
	})
	act("POST /app/meetings/{id}/minutes/unshare", func(c *ctx, m Row) (string, error) {
		if !leads(c, m) {
			return "", platform.ErrForbidden
		}
		_, err := a.DB.Run("DELETE FROM shares WHERE id=? AND meeting_id=?", c.F("share"), m.I("id"))
		return "The link does not work any more.", err
	})
	act("POST /app/meetings/{id}/minutes/send", func(c *ctx, m Row) (string, error) {
		if !leads(c, m) {
			return "", platform.ErrForbidden
		}
		if m.S("min_status") != "approved" {
			return "", platform.UserError("Only approved minutes can be sent.")
		}
		if !a.Allow(fmt.Sprintf("minutes:%d", m.I("id")), 5, time.Hour) {
			return "", platform.UserError("These minutes were sent several times already. Try again in an hour.")
		}
		d, err := s.version(m, m.I("min_version"))
		if err != nil {
			return "", err
		}
		xs, err := s.attendees(m.I("id"))
		if err != nil {
			return "", err
		}
		l, n := docLang(c, m), 0
		for _, x := range xs {
			if x.S("email") == "" || x.I("user_id") > 0 && x.S("role") == "" {
				continue // no address, or no longer in the team
			}
			text := s.chat(l, d)
			if x.I("user_id") > 0 {
				text += "\n\n" + a.Cfg.BaseURL + href(m, "/minutes")
			}
			s.mail(x.S("email"), a.Dict.T(l, "Minutes: %s", d.Title), text)
			n++
		}
		c.Audit("minutes.send", fmt.Sprintf("%s to %d", m.S("title"), n))
		if a.Cfg.SMTPHost == "" {
			return "Email is not set up on this server, so nothing was sent.", nil
		}
		return fmt.Sprintf("Sent to %d people.", n), nil
	})
	a.Public("GET /m/{token}", func(c *ctx) error {
		if !a.Allow("share:"+c.IP(), 60, time.Minute) {
			return platform.UserError("Too many requests. Try again in a minute.")
		}
		x, err := a.DB.One("SELECT x.*,m.min_version,m.min_status FROM shares x JOIN meetings m ON m.id=x.meeting_id JOIN workspaces w ON w.id=x.workspace_id AND w.status='active' WHERE x.hash=? AND x.expires_at>?", platform.Hash(c.R.PathValue("token")), platform.Now())
		if err != nil {
			return err
		}
		if x == nil {
			c.W.WriteHeader(http.StatusNotFound)
			return c.Render("error", Row{"Title": "This link does not work", "Text": "It has expired or was withdrawn. Ask the person who sent it for a new one.", "Code": 404})
		}
		d, err := s.version(Row{"id": x["meeting_id"]}, x.I("version"))
		if err != nil {
			return err
		}
		l := x.S("lang")
		if v := c.R.URL.Query().Get("lang"); slices.Contains(platform.Langs, v) {
			l = v
		}
		_, _ = a.DB.Run("UPDATE shares SET views=views+1 WHERE id=?", x.I("id"))
		html, err := a.Part(l, "doc", d)
		if err != nil {
			return err
		}
		h := c.W.Header()
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex")
		h.Set("Cache-Control", "no-store")
		return c.RenderIn(l, "shared", Row{"Title": d.Title, "Own": true, "Doc": html, "Until": x["expires_at"], "Newer": x.I("min_version") > x.I("version")})
	})
}

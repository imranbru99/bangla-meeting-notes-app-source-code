package app

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

var icsText = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r", "", "\n", `\n`)

// fold breaks long lines after at most 75 bytes, never inside of a letter.
func fold(l string) string {
	var b strings.Builder
	n := 0
	for _, r := range l {
		k := utf8.RuneLen(r)
		if n+k > 74 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += k
	}
	return b.String() + "\r\n"
}

// ics writes meetings as a calendar file.
func (s *service) ics(name string, ms []Row) string {
	host := "localhost"
	if u, err := url.Parse(s.a.Cfg.BaseURL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	stamp := func(n int64) string { return time.Unix(n, 0).UTC().Format("20060102T150405Z") }
	var b strings.Builder
	line := func(k, v string) { b.WriteString(fold(k + ":" + v)) }
	line("BEGIN", "VCALENDAR")
	line("VERSION", "2.0")
	line("PRODID", "-//"+Brand.Name+"//Meetings//EN")
	line("CALSCALE", "GREGORIAN")
	line("X-WR-CALNAME", icsText.Replace(name))
	for _, m := range ms {
		line("BEGIN", "VEVENT")
		line("UID", fmt.Sprintf("meeting-%d@%s", m.I("id"), host))
		line("DTSTAMP", stamp(m.I("created_at")))
		line("SEQUENCE", m.S("seq"))
		line("DTSTART", stamp(m.I("starts_at")))
		line("DTEND", stamp(m.I("starts_at")+m.I("minutes")*60))
		line("SUMMARY", icsText.Replace(m.S("title")))
		if p := m.S("place"); p != "" {
			line("LOCATION", icsText.Replace(p))
		} else if m.S("link") != "" {
			line("LOCATION", icsText.Replace(m.S("link")))
		}
		about := strings.TrimSpace(m.S("goal") + "\n" + m.S("link") + "\n" + s.a.Cfg.BaseURL + href(m, ""))
		line("DESCRIPTION", icsText.Replace(about))
		line("URL", s.a.Cfg.BaseURL+href(m, ""))
		if m.S("status") == "cancelled" {
			line("STATUS", "CANCELLED")
		} else {
			line("STATUS", "CONFIRMED")
			b.WriteString("BEGIN:VALARM\r\nACTION:DISPLAY\r\n")
			line("DESCRIPTION", icsText.Replace(m.S("title")))
			b.WriteString("TRIGGER:-PT15M\r\nEND:VALARM\r\n")
		}
		line("END", "VEVENT")
	}
	line("END", "VCALENDAR")
	return b.String()
}

func (s *service) newFeed(ws, uid int64) error {
	tok := platform.Token(24)
	_, err := s.a.DB.Run("INSERT INTO profiles(workspace_id,user_id,feed_token,feed_hash) VALUES(?,?,?,?) ON CONFLICT(workspace_id,user_id) DO UPDATE SET feed_token=excluded.feed_token,feed_hash=excluded.feed_hash", ws, uid, s.a.Seal(tok), platform.Hash(tok))
	return err
}

func sendCalendar(c *ctx, file, text string) error {
	c.W.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	_, err := c.W.Write([]byte(text))
	return err
}

func (s *service) calendarRoutes() {
	a := s.a
	a.Member("GET /app/meetings/{id}/invite.ics", "viewer", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		return sendCalendar(c, fmt.Sprintf("meeting-%d.ics", m.I("id")), s.ics(m.S("title"), []Row{m}))
	})
	a.Member("GET /app/calendar", "viewer", func(c *ctx) error {
		p, err := a.DB.One("SELECT feed_token FROM profiles WHERE workspace_id=? AND user_id=? AND feed_token<>''", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		link := ""
		if p != nil {
			link = a.Cfg.BaseURL + "/calendar/" + a.Open(p.S("feed_token")) + ".ics"
		}
		return c.Render("calendar", Row{"Title": "Meetings in your phone calendar", "Link": link})
	})
	a.Member("POST /app/calendar", "viewer", func(c *ctx) error {
		if err := s.newFeed(c.WSID(), c.UID()); err != nil {
			return err
		}
		return c.Go("/app/calendar", "Your calendar address is ready. An older one does not work any more.")
	})
	a.Public("GET /calendar/{file}", func(c *ctx) error {
		if !a.Allow("feed:"+c.IP(), 120, time.Hour) {
			return platform.UserError("Too many requests. Try again later.")
		}
		tok, ok := strings.CutSuffix(c.R.PathValue("file"), ".ics")
		if !ok || tok == "" {
			return platform.ErrNotFound
		}
		// the address stops working when the person leaves the team
		p, err := a.DB.One("SELECT p.workspace_id,p.user_id,w.name FROM profiles p JOIN members k ON k.workspace_id=p.workspace_id AND k.user_id=p.user_id JOIN users u ON u.id=p.user_id AND u.status='active' JOIN workspaces w ON w.id=p.workspace_id AND w.status='active' WHERE p.feed_hash=?", platform.Hash(tok))
		if err != nil {
			return err
		}
		if p == nil {
			return platform.ErrNotFound
		}
		ms, err := a.DB.All("SELECT m.* FROM meetings m JOIN attendees x ON x.meeting_id=m.id WHERE m.workspace_id=? AND x.user_id=? AND m.starts_at>? ORDER BY m.starts_at LIMIT 500", p.I("workspace_id"), p.I("user_id"), platform.Now()-90*86400)
		if err != nil {
			return err
		}
		c.W.Header().Set("Cache-Control", "private, max-age=600")
		return sendCalendar(c, "meetings.ics", s.ics(p.S("name"), ms))
	})
}

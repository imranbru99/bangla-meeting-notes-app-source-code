package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/agent"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

const (
	maxLines = 3000
	maxAudio = 25 << 20 // the limit of common speech services
)

var sounds = []string{".mp3", ".m4a", ".wav", ".webm", ".ogg", ".oga", ".opus", ".mp4", ".mpga", ".flac"}

// addLines stores an imported text and reads every line with the rules.
func (s *service) addLines(m Row, item, by int64, source string, said []extract.Said) (int, error) {
	if len(said) == 0 {
		return 0, platform.UserError("There is no text in it.")
	}
	if len(said) > maxLines {
		return 0, platform.UserError(fmt.Sprintf("This text has more than %d lines. Import it in parts.", maxLines))
	}
	ms, err := s.people(m.I("workspace_id"))
	if err != nil {
		return 0, err
	}
	team := cast(ms)
	err = s.tx(func(t *sql.Tx) error {
		if err := bump(t, m.I("id")); err != nil {
			return err
		}
		var pos float64
		if err := t.QueryRow("SELECT COALESCE(MAX(pos),0) FROM blocks WHERE meeting_id=?", m.I("id")).Scan(&pos); err != nil {
			return err
		}
		if item > 0 {
			var n int
			if err := t.QueryRow("SELECT COUNT(*) FROM agenda WHERE id=? AND meeting_id=?", item, m.I("id")).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				item = 0
			}
		}
		for i, l := range said {
			if l.Speaker == "" {
				l.Speaker, l.Text = extract.Speaker(l.Text, team)
			}
			text := []rune(l.Text)
			id, err := insert(t, "blocks", Row{"meeting_id": m.I("id"), "workspace_id": m.I("workspace_id"), "agenda_id": item, "pos": pos + float64(i) + 1, "text": string(text[:min(len(text), longest)]), "norm": extract.Normal(l.Speaker + " " + l.Text), "speaker": platform.Trunc(80, l.Speaker), "said_at": l.At, "source": source, "created_by": by, "updated_by": by, "created_at": platform.Now(), "updated_at": platform.Now()})
			if err != nil {
				return err
			}
			if err := s.suggest(t, m, id); err != nil {
				return err
			}
		}
		return nil
	})
	return len(said), err
}

// accept confirms a finding with the values that the person sees. It counts once, however often it is clicked.
func (s *service) accept(v view, f Row, title string, owner int64, due, priority string) (int64, error) {
	title = platform.Trunc(200, strings.TrimSpace(title))
	if title == "" {
		return 0, platform.UserError("Enter what has to be done.")
	}
	if owner > 0 && !s.isMember(v.ws, owner) {
		return 0, platform.UserError("Choose a person from the team.")
	}
	if due != "" && !isDay(due) {
		return 0, platform.UserError("Enter a valid date.")
	}
	if !oneOf(priority, "low", "normal", "high") {
		priority = "normal"
	}
	task := int64(0)
	err := s.tx(func(t *sql.Tx) error {
		ok, err := changed(t, "UPDATE suggestions SET status='accepted' WHERE id=? AND workspace_id=? AND status='open'", f.I("id"), v.ws)
		if err != nil {
			return err
		}
		if !ok {
			return platform.UserError("Somebody has already dealt with this one.")
		}
		if err := bump(t, f.I("meeting_id")); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE blocks SET kind=?,updated_at=? WHERE id=? AND (kind='note' OR ?<>'action')", f.S("kind"), platform.Now(), f.I("block_id"), f.S("kind")); err != nil {
			return err
		}
		if f.S("kind") != extract.Action {
			return nil
		}
		var series int64
		if err := t.QueryRow("SELECT series_id FROM meetings WHERE id=?", f.I("meeting_id")).Scan(&series); err != nil {
			return err
		}
		task, err = insert(t, "tasks", Row{"workspace_id": v.ws, "meeting_id": f.I("meeting_id"), "series_id": series, "block_id": f.I("block_id"), "title": title, "owner_id": owner, "due": due, "priority": priority, "norm": extract.Normal(title), "created_by": v.uid, "created_at": platform.Now(), "updated_at": platform.Now()})
		return err
	})
	if err != nil {
		return 0, err
	}
	if task > 0 && owner > 0 && owner != v.uid {
		s.a.Notify(owner, "New task for you: "+title, fmt.Sprintf("/app/tasks/%d", task))
	}
	return task, nil
}

// finding loads an open finding of a meeting that the person may see.
func (s *service) finding(v view, id int64) (Row, Row, error) {
	f, err := s.a.DB.One("SELECT * FROM suggestions WHERE id=? AND workspace_id=?", id, v.ws)
	if err != nil {
		return nil, nil, err
	}
	if f == nil {
		return nil, nil, platform.ErrNotFound
	}
	m, err := s.meeting(v, f.I("meeting_id"))
	return f, m, err
}

// model returns the connected language model: that of the workspace, else the shared one.
func (s *service) model(ws Row) agent.Model {
	t := 0.0
	if ws.S("llm_base") != "" && ws.S("llm_model") != "" {
		return agent.Model{Base: ws.S("llm_base"), Name: ws.S("llm_model"), Key: s.a.Open(ws.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, Temperature: &t, MaxTokens: 4000}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true, Temperature: &t, MaxTokens: 4000}
}

// speech returns the connected speech service.
func (s *service) speech(ws Row) agent.Model {
	if ws.S("stt_base") != "" && ws.S("stt_model") != "" {
		return agent.Model{Base: ws.S("stt_base"), Name: ws.S("stt_model"), Key: s.a.Open(ws.S("stt_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet}
	}
	return agent.Model{Base: s.a.Cfg.STTBase, Name: s.a.Cfg.STTModel, Key: s.a.Cfg.STTKey, AllowPrivate: true}
}

// readWithModel asks the model about the lines of a meeting and adds what the rules missed.
func (s *service) readWithModel(x context.Context, md agent.Model, m Row) (int, error) {
	bs, err := s.a.DB.All("SELECT id,text,speaker FROM blocks WHERE meeting_id=? AND text<>'' ORDER BY pos,id LIMIT 900", m.I("id"))
	if err != nil {
		return 0, err
	}
	ms, err := s.people(m.I("workspace_id"))
	if err != nil {
		return 0, err
	}
	team, day, added := cast(ms), local(m.I("starts_at")), 0
	for part := range slices.Chunk(bs, 120) {
		ls := []extract.Line{}
		for _, b := range part {
			ls = append(ls, extract.Line{Text: b.S("text"), Speaker: b.S("speaker")})
		}
		found, err := askModel(x, md, ls, day, team)
		if err != nil {
			return added, err
		}
		if err := s.tx(func(t *sql.Tx) error {
			for _, f := range found {
				id := part[f.Line].I("id")
				// a finding that a person has answered stays answered; an open one of the rules gets the better title
				ok, err := changed(t, "INSERT INTO suggestions(workspace_id,meeting_id,block_id,kind,title,owner_id,due,why,engine) SELECT ?,?,b.id,?,?,?,?,?,? FROM blocks b WHERE b.id=? AND (b.kind='note' OR ?='action') AND NOT EXISTS(SELECT 1 FROM tasks k WHERE k.block_id=b.id AND ?='action') ON CONFLICT(block_id,kind) DO UPDATE SET title=excluded.title,owner_id=CASE WHEN excluded.owner_id>0 THEN excluded.owner_id ELSE owner_id END,due=CASE WHEN due='' THEN excluded.due ELSE due END,engine=excluded.engine WHERE status='open'",
					m.I("workspace_id"), m.I("id"), f.Kind, f.Title, f.Owner, f.Due, f.Why, md.Name, id, f.Kind, f.Kind)
				if err != nil {
					return err
				}
				if ok {
					added++
				}
			}
			return nil
		}); err != nil {
			return added, err
		}
	}
	return added, nil
}

func human(err error) string {
	if f := (*agent.Failure)(nil); errors.As(err, &f) {
		return f.Error()
	}
	return "the text could not be read"
}

func (s *service) reviewRoutes() {
	a := s.a
	a.Member("GET /app/meetings/{id}/review", "editor", func(c *ctx) error {
		d, err := s.frame(c, "review")
		if err != nil {
			return err
		}
		m := d["M"].(Row)
		if d["Rows"], err = a.DB.All("SELECT f.*,b.text,b.speaker,b.said_at,b.created_by AS writer,b.source,g.title AS item FROM suggestions f JOIN blocks b ON b.id=f.block_id LEFT JOIN agenda g ON g.id=b.agenda_id WHERE f.meeting_id=? AND f.status='open' ORDER BY b.pos,f.id", m.I("id")); err != nil {
			return err
		}
		for _, f := range d["Rows"].([]Row) {
			f["a"], f["hit"], f["z"] = highlight(f.S("text"), f.S("due_words"))
		}
		if d["Team"], err = s.people(c.WSID()); err != nil {
			return err
		}
		if d["Done"], err = a.DB.All("SELECT status,kind,COUNT(*) AS n FROM suggestions WHERE meeting_id=? AND status<>'open' GROUP BY status,kind", m.I("id")); err != nil {
			return err
		}
		d["Lines"] = a.DB.Int("SELECT COUNT(*) FROM blocks WHERE meeting_id=? AND text<>''", m.I("id"))
		d["Model"] = s.model(c.WS).Ready()
		d["Problem"] = strings.TrimPrefix(m.S("reading"), "failed: ")
		if !strings.HasPrefix(m.S("reading"), "failed: ") {
			d["Problem"] = ""
		}
		return c.Render("review", d)
	})
	a.Member("POST /app/findings/{id}", "editor", func(c *ctx) error {
		f, m, err := s.finding(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		back := href(m, "/review")
		if c.F("back") == "room" {
			back = href(m, "/room")
		}
		if c.F("do") == "dismiss" {
			if _, err := a.DB.Run("UPDATE suggestions SET status='dismissed' WHERE id=? AND status='open'", f.I("id")); err != nil {
				return err
			}
			s.touch(m.I("id"))
			return c.Go(back, "")
		}
		title := c.F("title")
		if title == "" {
			title = f.S("title")
		}
		due, err := cleanDay(c, "due")
		if err != nil {
			return err
		}
		if _, err := s.accept(look(c), f, title, Row{"n": c.F("owner")}.I("n"), due, c.F("priority")); err != nil {
			return err
		}
		s.touch(m.I("id"))
		s.tell(c.WSID(), "tasks")
		msg := map[string]string{extract.Action: "The task is added.", extract.Decision: "The decision is recorded.", extract.Question: "The question is on the list."}[f.S("kind")]
		return c.Go(back, msg)
	})
	a.Member("POST /app/meetings/{id}/review/all", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		n := 0
		for _, v := range c.Values("id") {
			f, _, err := s.finding(look(c), Row{"n": v}.I("n"))
			if err != nil {
				return err
			}
			if f.I("meeting_id") != m.I("id") {
				return platform.ErrNotFound
			}
			if _, err := s.accept(look(c), f, f.S("title"), f.I("owner_id"), f.S("due"), "normal"); err == nil {
				n++
			} else if ue := platform.UserError(""); !errors.As(err, &ue) || ue == locked {
				return err
			}
		}
		s.touch(m.I("id"))
		s.tell(c.WSID(), "tasks")
		return c.Go(href(m, "/review"), fmt.Sprintf("Added: %d", n))
	})
	a.Member("POST /app/meetings/{id}/review/model", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		md := s.model(c.WS)
		if !md.Ready() {
			return platform.UserError("Connect a language model under Settings first.")
		}
		if m.S("min_status") != "draft" {
			return locked
		}
		if err := a.CheckQuota(c.WSID(), "readings"); err != nil {
			return err
		}
		n, err := a.DB.Changed("UPDATE meetings SET reading='now' WHERE id=? AND reading<>'now'", m.I("id"))
		if err != nil {
			return err
		}
		if n == 0 {
			return c.Go(href(m, "/review"), "The model is still reading.")
		}
		if err := a.Spend(c.WSID(), "readings", 1); err != nil {
			_, _ = a.DB.Run("UPDATE meetings SET reading='' WHERE id=?", m.I("id"))
			return err
		}
		uid := c.UID()
		go func() {
			x, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
			defer cancel()
			state := ""
			if added, err := s.readWithModel(x, md, m); err != nil {
				slog.Warn("model reading failed", "meeting", m.I("id"), "err", err)
				state = "failed: " + human(err)
				a.Notify(uid, "The model could not read the notes: "+m.S("title"), href(m, "/review"))
			} else {
				a.Notify(uid, fmt.Sprintf("The model has read the notes. New or improved findings: %d", added), href(m, "/review"))
			}
			_, _ = a.DB.Run("UPDATE meetings SET reading=? WHERE id=?", state, m.I("id"))
			s.touch(m.I("id"))
			s.tell(m.I("workspace_id"), "notes")
		}()
		return c.Go(href(m, "/review"), "The model is reading the notes. You can keep working.")
	})
	a.Member("GET /app/meetings/{id}/import", "editor", func(c *ctx) error {
		d, err := s.frame(c, "import")
		if err != nil {
			return err
		}
		if d["Imports"], err = a.DB.All("SELECT * FROM imports WHERE meeting_id=? ORDER BY id DESC LIMIT 20", d["M"].(Row).I("id")); err != nil {
			return err
		}
		d["Speech"], d["Sounds"] = s.speech(c.WS).Ready(), strings.Join(sounds, ",")
		return c.Render("import", d)
	})
	a.Member("POST /app/meetings/{id}/import", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		text, name := c.F("text"), "Pasted text"
		if f, h, err := c.R.FormFile("file"); err == nil {
			defer f.Close()
			if !oneOf(strings.ToLower(filepath.Ext(h.Filename)), ".txt", ".vtt", ".srt") {
				return platform.UserError("Choose a .txt, .vtt or .srt file.")
			}
			b, err := io.ReadAll(io.LimitReader(f, 2<<20+1))
			if err != nil {
				return err
			}
			if len(b) > 2<<20 {
				return platform.UserError("The file is larger than 2 MB.")
			}
			if text, err = extract.Decode(b); err != nil {
				return platform.UserError("This file is not Unicode text. Save it as UTF-8 first. Text in old fonts such as SutonnyMJ has to be converted to Unicode.")
			}
			name = platform.Trunc(120, h.Filename)
		}
		n, err := s.addLines(m, Row{"n": c.F("item")}.I("n"), c.UID(), "import", extract.Transcript(text))
		if err != nil {
			return err
		}
		if _, err := a.DB.Insert("imports", Row{"meeting_id": m.I("id"), "workspace_id": c.WSID(), "name": name, "status": "done", "lines": n, "created_by": c.UID(), "created_at": platform.Now()}); err != nil {
			return err
		}
		c.Audit("notes.import", fmt.Sprintf("%s, %d lines", name, n))
		s.touch(m.I("id"))
		return c.Go(href(m, "/review"), fmt.Sprintf("Lines added: %d", n))
	})
	a.Member("POST /app/meetings/{id}/audio", "editor", func(c *ctx) error {
		m, err := s.meeting(look(c), c.ID("id"))
		if err != nil {
			return err
		}
		sp := s.speech(c.WS)
		if !sp.Ready() {
			return platform.UserError("Recordings need a speech service. An organiser can connect one under Settings.")
		}
		if m.S("min_status") != "draft" {
			return locked
		}
		f, h, err := c.R.FormFile("file")
		if err != nil {
			return platform.UserError("Choose a recording of at most 25 MB.")
		}
		defer f.Close()
		ext := strings.ToLower(filepath.Ext(h.Filename))
		if !slices.Contains(sounds, ext) {
			return platform.UserError("Choose a sound file such as .mp3, .m4a, .wav, .ogg or .webm.")
		}
		b, err := io.ReadAll(io.LimitReader(f, maxAudio+1))
		if err != nil || len(b) > maxAudio || len(b) == 0 {
			return platform.UserError("Choose a recording of at most 25 MB.")
		}
		if err := a.Spend(c.WSID(), "recordings", 1); err != nil {
			return err
		}
		id, err := a.DB.Insert("imports", Row{"meeting_id": m.I("id"), "workspace_id": c.WSID(), "name": platform.Trunc(120, h.Filename), "status": "reading", "created_by": c.UID(), "created_at": platform.Now()})
		if err != nil {
			return err
		}
		c.Audit("notes.audio", h.Filename)
		lang, item, uid := c.F("lang"), Row{"n": c.F("item")}.I("n"), c.UID()
		if !oneOf(lang, "bn", "en") {
			lang = ""
		}
		// the recording stays in memory until it is read and is never stored
		go func() {
			x, cancel := context.WithTimeout(context.Background(), 11*time.Minute)
			defer cancel()
			s.transcribe(x, sp, m, id, item, uid, "recording"+ext, b, lang)
		}()
		return c.Go(href(m, "/import"), "The recording is being turned into text. You get a message when it is ready.")
	})
}

func (s *service) transcribe(x context.Context, sp agent.Model, m Row, id, item, uid int64, name string, sound []byte, lang string) {
	text, err := sp.Transcribe(x, name, sound, lang)
	n, problem := 0, ""
	if err != nil {
		problem = human(err)
	} else {
		said := []extract.Said{}
		for _, l := range extract.Sentences(text) {
			said = append(said, extract.Said{Text: l})
		}
		var ue platform.UserError
		if n, err = s.addLines(m, item, uid, "audio", said); errors.As(err, &ue) {
			problem = ue.Error()
		} else if err != nil {
			problem = "the text could not be stored"
		}
	}
	if problem != "" {
		slog.Warn("recording not read", "import", id, "reason", problem)
		_, _ = s.a.DB.Run("UPDATE imports SET status='failed',error=? WHERE id=?", problem, id)
		s.a.Notify(uid, "A recording could not be read: "+m.S("title"), href(m, "/import"))
	} else {
		_, _ = s.a.DB.Run("UPDATE imports SET status='done',lines=? WHERE id=?", n, id)
		s.a.Notify(uid, "A recording is now text: "+m.S("title"), href(m, "/review"))
	}
	s.touch(m.I("id"))
	s.tell(m.I("workspace_id"), "notes")
}

// highlight finds the words of a due date in the original text, whatever digits or spelling it uses.
func highlight(text, words string) (before, hit, after string) {
	want := extract.Words(words)
	if len(want) == 0 {
		return text, "", ""
	}
	type span struct{ a, z int }
	ws, start := []span{}, -1
	for i, r := range text + " " {
		if r == ' ' || r == '\n' {
			if start >= 0 {
				ws = append(ws, span{start, i})
			}
			start = -1
		} else if start < 0 {
			start = i
		}
	}
	for i := range ws {
		for j := i; j < len(ws) && j < i+len(want)+1; j++ {
			if slices.Equal(extract.Words(text[ws[i].a:ws[j].z]), want) {
				return text[:ws[i].a], text[ws[i].a:ws[j].z], text[ws[j].z:]
			}
		}
	}
	return text, "", ""
}

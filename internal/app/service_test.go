package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/agent"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/web"
)

type office struct {
	*service
	t                                  *testing.T
	ws                                 int64
	owner, manager, editor, guest, lee int64 // lee owns another workspace
	other                              int64
	srv                                *httptest.Server
	in                                 map[string]*http.Client
}

func open(t *testing.T) *office {
	t.Helper()
	a, err := platform.New(platform.Config{DataDir: t.TempDir(), Secret: "test", BaseURL: "http://x"}, Brand, web.FS)
	if err != nil {
		t.Fatal(err)
	}
	bg, stop := context.WithCancel(context.Background())
	stop() // no background work
	if err := Setup(bg, a); err != nil {
		t.Fatal(err)
	}
	o := &office{service: &service{a: a, mail: func(string, string, string) {}, guests: newLobby()}, t: t, in: map[string]*http.Client{}}
	user := func(name string) int64 {
		id, err := a.CreateUser(name, strings.ToLower(name)+"@x.test", "a-long-password", "user")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	o.owner, o.manager, o.editor, o.guest, o.lee = user("Nadia"), user("Karim"), user("Rina"), user("Tanvir"), user("Lee")
	if o.ws, err = a.CreateWorkspace("Office", o.owner); err != nil {
		t.Fatal(err)
	}
	if o.other, err = a.CreateWorkspace("Other", o.lee); err != nil {
		t.Fatal(err)
	}
	for id, r := range map[int64]string{o.manager: "manager", o.editor: "editor", o.guest: "viewer"} {
		if err := a.AddMember(o.ws, id, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.DB.Run("UPDATE users SET lang='en'"); err != nil {
		t.Fatal(err)
	}
	o.srv = httptest.NewServer(a.Handler())
	t.Cleanup(func() { o.srv.Close(); _ = a.DB.Close() })
	return o
}

// as asks for a page as a person and returns the status and the text.
func (o *office) as(who, method, path string, form url.Values) (int, string) {
	o.t.Helper()
	c := o.in[who]
	if c == nil {
		jar, _ := cookiejar.New(nil)
		c = &http.Client{Jar: jar}
		o.in[who] = c
		if who != "" {
			r, err := c.PostForm(o.srv.URL+"/login", url.Values{"email": {who + "@x.test"}, "password": {"a-long-password"}})
			if err != nil {
				o.t.Fatal(err)
			}
			r.Body.Close()
		}
	}
	req, _ := http.NewRequest(method, o.srv.URL+path, strings.NewReader(form.Encode()))
	if method != "GET" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return o.do(c, req)
}

func (o *office) do(c *http.Client, req *http.Request) (int, string) {
	r, err := c.Do(req)
	if err != nil {
		o.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func (o *office) must(err error) {
	o.t.Helper()
	if err != nil {
		o.t.Fatal(err)
	}
}

func (o *office) meet(title string, at time.Time, private bool, rule string, people ...int64) Row {
	o.t.Helper()
	id, err := o.schedule(o.ws, o.manager, Plan{Title: title, Lang: "bn", Start: at, Minutes: 30, Chair: o.manager, Private: private, People: people, Rule: rule, Agenda: []Item{{"First", 10}, {"Second", 10}}})
	o.must(err)
	return o.row(id)
}

func (o *office) row(id int64) Row {
	o.t.Helper()
	m, err := o.a.DB.One("SELECT * FROM meetings WHERE id=?", id)
	o.must(err)
	return m
}

func (o *office) line(m Row, by int64, text string) int64 {
	o.t.Helper()
	id, err := o.addLine(m, Row{"text": text, "created_by": by}, 0)
	o.must(err)
	return id
}

func TestGuestSeesOnlyInvitedMeetings(t *testing.T) {
	o := open(t)
	hers := o.meet("Shared topic", now().Add(time.Hour), false, "", o.guest)
	theirs := o.meet("Hidden topic", now().Add(2*time.Hour), false, "")
	for _, m := range []Row{hers, theirs} {
		b := o.line(m, o.manager, "We decided on zebra for "+m.S("title"))
		o.must(o.markLine(m, b, "decision"))
		_, err := o.newTask(view{o.ws, o.manager, "manager"}, Row{"title": "zebra work of " + m.S("title"), "meeting_id": m["id"]})
		o.must(err)
	}
	_, err := o.newTask(view{o.ws, o.manager, "manager"}, Row{"title": "zebra loose Hidden topic"})
	o.must(err)
	o.must(o.newFeed(o.ws, o.guest))
	p, err := o.a.DB.One("SELECT feed_token FROM profiles WHERE user_id=?", o.guest)
	o.must(err)
	for _, path := range []string{"/app", "/app/meetings", "/app/tasks?who=all", "/app/tasks?who=all&view=list", "/app/tasks/export.csv", "/app/decisions", "/app/search?q=zebra", "/calendar/" + o.a.Open(p.S("feed_token")) + ".ics"} {
		code, body := o.as("tanvir", "GET", path, nil)
		if code != 200 || strings.Contains(body, "Hidden topic") {
			t.Errorf("%s: %d, or it shows a hidden meeting", path, code)
		}
		if !strings.Contains(body, "Shared topic") {
			t.Errorf("%s does not show the meeting of the guest", path)
		}
	}
	id := theirs.S("id")
	for _, path := range []string{"", "/room", "/minutes", "/minutes.txt", "/invite.ics", "/live"} {
		if code, _ := o.as("tanvir", "GET", "/app/meetings/"+id+path, nil); code != 404 {
			t.Errorf("guest on %q of a hidden meeting: %d", path, code)
		}
	}
	for _, path := range []string{"/app/report", "/app/report/export.csv", "/app/people", "/app/meetings/" + hers.S("id") + "/review", "/app/meetings/" + hers.S("id") + "/import", "/app/word_pairs", "/app/agenda_templates", "/app/team"} {
		if code, _ := o.as("tanvir", "GET", path, nil); code != 403 {
			t.Errorf("guest on %s: %d", path, code)
		}
	}
	// a guest writes nothing into the notes
	o.as("tanvir", "POST", "/app/meetings/"+hers.S("id")+"/blocks", url.Values{"text": {"guest text"}})
	if o.a.DB.Int("SELECT COUNT(*) FROM blocks WHERE text='guest text'") != 0 {
		t.Error("a guest wrote a line")
	}
	// nor moves the tasks of others, but does move their own
	other := o.a.DB.Int("SELECT id FROM tasks WHERE title LIKE '%Shared%'")
	o.as("tanvir", "POST", fmt.Sprintf("/app/tasks/%d/status", other), url.Values{"status": {"done"}})
	if o.a.DB.Int("SELECT COUNT(*) FROM tasks WHERE status='done'") != 0 {
		t.Error("a guest closed the task of somebody else")
	}
	own, err := o.newTask(view{o.ws, o.manager, "manager"}, Row{"title": "own", "owner_id": o.guest})
	o.must(err)
	o.as("tanvir", "POST", fmt.Sprintf("/app/tasks/%d/status", own), url.Values{"status": {"done"}})
	if o.a.DB.Int("SELECT COUNT(*) FROM tasks WHERE status='done'") != 1 {
		t.Error("a guest cannot close their own task")
	}
}

func TestPrivateMeetings(t *testing.T) {
	o := open(t)
	id, err := o.schedule(o.ws, o.owner, Plan{Title: "Salaries", Start: now().Add(time.Hour), Minutes: 30, Chair: o.owner, Private: true})
	o.must(err)
	o.line(o.row(id), o.owner, "The salary of Rina is 50000")
	for who, seen := range map[string]bool{"nadia": true, "karim": false, "rina": false, "tanvir": false, "lee": false} {
		if code, _ := o.as(who, "GET", fmt.Sprintf("/app/meetings/%d/room", id), nil); (code == 200) != seen {
			t.Errorf("%s: %d", who, code)
		}
		_, body := o.as(who, "GET", "/app/search?q=50000", nil)
		if strings.Contains(body, "The salary") != seen {
			t.Errorf("search of %s", who)
		}
	}
}

func TestWorkspacesAreSeparate(t *testing.T) {
	o := open(t)
	m := o.meet("Ours", now().Add(time.Hour), false, "")
	b := o.line(m, o.manager, "Rina will call the bank tomorrow")
	task, err := o.newTask(view{o.ws, o.owner, "owner"}, Row{"title": "Our work"})
	o.must(err)
	f := o.a.DB.Int("SELECT id FROM suggestions WHERE block_id=?", b)
	if f == 0 {
		t.Fatal("no finding")
	}
	for _, x := range []struct {
		path string
		form url.Values
	}{
		{fmt.Sprintf("/app/meetings/%d/blocks", m.I("id")), url.Values{"text": {"x"}}},
		{fmt.Sprintf("/app/meetings/%d/cancel", m.I("id")), nil},
		{fmt.Sprintf("/app/meetings/%d/start", m.I("id")), nil},
		{fmt.Sprintf("/app/findings/%d", f), url.Values{"do": {"add"}, "title": {"x"}}},
		{fmt.Sprintf("/app/decisions/%d", b), url.Values{"state": {"changed"}}},
		{fmt.Sprintf("/app/tasks/%d", task), url.Values{"title": {"taken"}}},
		{fmt.Sprintf("/app/tasks/%d/status", task), url.Values{"status": {"done"}}},
		{fmt.Sprintf("/app/people/%d", o.editor), url.Values{"names": {"x"}}},
	} {
		if code, _ := o.as("lee", "POST", x.path, x.form); code != 404 {
			t.Errorf("%s from another workspace: %d", x.path, code)
		}
	}
	if o.a.DB.Int("SELECT COUNT(*) FROM tasks WHERE title='Our work' AND status='open'") != 1 {
		t.Error("the task changed")
	}
	// a task cannot be given to a person of another workspace
	if _, err := o.newTask(view{o.ws, o.owner, "owner"}, Row{"title": "x", "owner_id": o.lee}); err == nil {
		t.Error("a stranger got a task")
	}
}

func TestLinesAreNotLost(t *testing.T) {
	o := open(t)
	m := o.meet("Room", now(), false, "")
	id := o.line(m, o.manager, "first")
	var wg sync.WaitGroup
	var mu sync.Mutex
	won, clashes := 0, 0
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := o.saveLine(m, id, 1, o.manager, fmt.Sprintf("text %d", i))
			mu.Lock()
			defer mu.Unlock()
			var c Clash
			if err == nil {
				won++
			} else if errors.As(err, &c) && c.Version == 2 && strings.HasPrefix(c.Text, "text") {
				clashes++
			} else {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if won != 1 || clashes != 11 {
		t.Errorf("%d saved, %d clashes", won, clashes)
	}
	// new lines at the same moment all stay
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := o.addLine(m, Row{"text": fmt.Sprintf("line %d", i), "created_by": o.editor}, id); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := o.a.DB.Int("SELECT COUNT(DISTINCT pos) FROM blocks WHERE meeting_id=?", m.I("id")); n != 13 {
		t.Errorf("%d different places for 13 lines", n)
	}
}

func TestFindingCountsOnce(t *testing.T) {
	o := open(t)
	o.must(func() error {
		_, err := o.a.DB.Run("INSERT INTO profiles(workspace_id,user_id,names) VALUES(?,?,'রিনা, রিনা আপা')", o.ws, o.editor)
		return err
	}())
	m := o.meet("Room", time.Date(2027, 1, 6, 10, 0, 0, 0, platform.Zone), false, "")
	o.line(m, o.manager, "রিনা আপা রবিবারের মধ্যে quotation পাঠাবেন।")
	f, err := o.a.DB.One("SELECT * FROM suggestions WHERE meeting_id=?", m.I("id"))
	o.must(err)
	if f.I("owner_id") != o.editor || f.S("due") != "2027-01-10" {
		t.Fatalf("found %v", f)
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = o.accept(view{o.ws, o.manager, "manager"}, f, f.S("title"), f.I("owner_id"), f.S("due"), "normal")
		}()
	}
	wg.Wait()
	if n := o.a.DB.Int("SELECT COUNT(*) FROM tasks"); n != 1 {
		t.Errorf("%d tasks from one finding", n)
	}
}

func TestAddAllFindings(t *testing.T) {
	o := open(t)
	m := o.meet("Room", time.Date(2027, 1, 6, 10, 0, 0, 0, platform.Zone), false, "")
	o.line(m, o.manager, "Rina will call the bank by Tuesday")
	o.line(m, o.manager, "সিদ্ধান্ত হলো, শুক্রবার বন্ধ থাকবে।")
	fs, err := o.a.DB.All("SELECT id FROM suggestions WHERE status='open'")
	o.must(err)
	ids := url.Values{}
	for _, f := range fs {
		ids.Add("id", f.S("id"))
	}
	if len(fs) != 2 {
		t.Fatalf("%d findings", len(fs))
	}
	o.as("karim", "POST", fmt.Sprintf("/app/meetings/%d/review/all", m.I("id")), ids)
	if o.a.DB.Int("SELECT COUNT(*) FROM tasks WHERE owner_id=? AND due='2027-01-12'", o.editor) != 1 || o.a.DB.Int("SELECT COUNT(*) FROM blocks WHERE kind='decision'") != 1 {
		t.Error("the findings were not added")
	}
}

func TestApprovalLocks(t *testing.T) {
	o := open(t)
	m := o.meet("Minutes", now().Add(-time.Hour), false, "")
	line := o.line(m, o.manager, "We decided to close on Friday")
	if _, err := o.approve(o.row(m.I("id")), o.manager, o.row(m.I("id")).I("rev")); err == nil {
		t.Error("approved before the end")
	}
	o.must(o.start(m, o.manager))
	_, err := o.finish(o.row(m.I("id")))
	o.must(err)
	path := fmt.Sprintf("/app/meetings/%d/minutes/", m.I("id"))
	rev := o.row(m.I("id")).S("rev")
	// neither a member nor an organiser who is not the chair
	o.as("rina", "POST", path+"approve", url.Values{"rev": {rev}})
	if o.row(m.I("id")).S("min_status") != "draft" {
		t.Fatal("a member approved the minutes")
	}
	// somebody changes a line after the chair opened the page
	_, err = o.saveLine(m, line, 1, o.editor, "We decided to close on Saturday")
	o.must(err)
	o.as("karim", "POST", path+"approve", url.Values{"rev": {rev}})
	if o.row(m.I("id")).S("min_status") != "draft" {
		t.Fatal("approved a text that the chair did not read")
	}
	rev = o.row(m.I("id")).S("rev")
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = o.approve(o.row(m.I("id")), o.manager, Row{"n": rev}.I("n")) }()
	}
	wg.Wait()
	if n := o.a.DB.Int("SELECT COUNT(*) FROM minutes"); n != 1 {
		t.Fatalf("%d versions", n)
	}
	if _, err := o.saveLine(m, line, 2, o.editor, "changed later"); err == nil {
		t.Error("the notes are not locked")
	}
	if _, err := o.addLine(m, Row{"text": "late"}, 0); err == nil {
		t.Error("a line was added to approved minutes")
	}
	if _, err := o.newTask(view{o.ws, o.owner, "owner"}, Row{"title": "late", "meeting_id": m["id"]}); err == nil {
		t.Error("a task was added to approved minutes")
	}
	// reopened, changed and approved again: the first version stays as it was
	o.as("nadia", "POST", path+"reopen", nil)
	_, err = o.saveLine(m, line, 2, o.editor, "We decided to close on Monday")
	o.must(err)
	n, err := o.approve(o.row(m.I("id")), o.owner, o.row(m.I("id")).I("rev"))
	o.must(err)
	one, err := o.version(m, 1)
	o.must(err)
	two, err := o.version(m, 2)
	o.must(err)
	if n != 2 || !strings.Contains(one.Parts[len(one.Parts)-1].Lines[0].Text, "Saturday") || !strings.Contains(two.Parts[len(two.Parts)-1].Lines[0].Text, "Monday") {
		t.Errorf("versions: %+v %+v", one.Parts, two.Parts)
	}
}

func TestShareLink(t *testing.T) {
	o := open(t)
	m := o.meet("Shared minutes", now().Add(-time.Hour), false, "")
	o.must(o.start(m, o.manager))
	_, err := o.finish(o.row(m.I("id")))
	o.must(err)
	path := fmt.Sprintf("/app/meetings/%d/minutes/", m.I("id"))
	o.as("karim", "POST", path+"share", url.Values{"days": {"7"}})
	if o.a.DB.Int("SELECT COUNT(*) FROM shares") != 0 {
		t.Fatal("a draft was shared")
	}
	_, err = o.approve(o.row(m.I("id")), o.manager, o.row(m.I("id")).I("rev"))
	o.must(err)
	o.as("rina", "POST", path+"share", url.Values{"days": {"7"}})
	if o.a.DB.Int("SELECT COUNT(*) FROM shares") != 0 {
		t.Fatal("a member shared the minutes")
	}
	o.as("karim", "POST", path+"share", url.Values{"days": {"7"}})
	x, err := o.a.DB.One("SELECT * FROM shares")
	o.must(err)
	tok := o.a.Open(x.S("token"))
	if len(tok) < 32 || strings.Contains(x.S("token")+x.S("hash"), tok) {
		t.Error("the token is short or stored in clear")
	}
	if code, body := o.as("", "GET", "/m/"+tok, nil); code != 200 || !strings.Contains(body, "Shared minutes") {
		t.Errorf("shared page: %d", code)
	}
	_, err = o.a.DB.Run("UPDATE shares SET expires_at=?", platform.Now()-1)
	o.must(err)
	for _, bad := range []string{tok, "wrong"} {
		if code, body := o.as("", "GET", "/m/"+bad, nil); code != 404 || strings.Contains(body, "Shared minutes") {
			t.Errorf("expired or wrong link: %d", code)
		}
	}
}

func TestSeriesDates(t *testing.T) {
	z := platform.Zone
	first := time.Date(2027, 1, 31, 10, 0, 0, 0, z)
	for n, want := range []string{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"} {
		if got := occurrence(first, "monthly", n).Format(dayForm); got != want {
			t.Errorf("month %d: %s, not %s", n, got, want)
		}
	}
	if got := occurrence(first, "fortnightly", 2).Format(dayForm); got != "2027-02-28" {
		t.Error(got)
	}
}

func TestSeriesCarriesTasks(t *testing.T) {
	o := open(t)
	m := o.meet("Weekly", now().Add(-8*24*time.Hour), false, "weekly")
	all, err := o.a.DB.All("SELECT * FROM meetings WHERE series_id=? ORDER BY starts_at", m.I("series_id"))
	o.must(err)
	if len(all) != ahead+2 {
		t.Fatalf("%d meetings", len(all))
	}
	o.must(o.extend(m.I("series_id"), time.Now())) // twice makes no more
	if n := o.a.DB.Int("SELECT COUNT(*) FROM meetings"); n != int64(len(all)) {
		t.Errorf("%d meetings after a second run", n)
	}
	v := view{o.ws, o.manager, "manager"}
	open1, err := o.newTask(v, Row{"title": "stays open", "meeting_id": m["id"]})
	o.must(err)
	done, err := o.newTask(v, Row{"title": "gets done", "meeting_id": m["id"]})
	o.must(err)
	d, err := o.task(v, done)
	o.must(err)
	o.must(o.setTask(v, d, Row{"status": "done"}))
	for i := 1; i <= 2; i++ {
		o.must(o.start(all[i], o.manager))
	}
	ts, err := o.carriedFor(v, o.row(all[2].I("id")))
	o.must(err)
	if len(ts) != 1 || ts[0].I("id") != open1 || ts[0].I("times") != 2 {
		t.Errorf("carried: %v", ts)
	}
}

func TestWeeklyReport(t *testing.T) {
	o := open(t)
	last := addDays(sunday(today()), -7)
	add := func(title, due string, made, done string) {
		r := Row{"workspace_id": o.ws, "title": title, "owner_id": o.editor, "due": due, "created_at": midnight(made), "status": "open"}
		if done != "" {
			r["status"], r["done_at"] = "done", midnight(done)+3600
		}
		_, err := o.a.DB.Insert("tasks", r)
		o.must(err)
	}
	add("on time", addDays(last, 2), addDays(last, -3), addDays(last, 2))
	add("done late", addDays(last, 1), last, addDays(last, 3))
	add("late then, done after", addDays(last, 4), last, addDays(last, 8))
	add("late since long", addDays(last, -9), addDays(last, -20), "")
	add("finished before", addDays(last, -2), addDays(last, -9), addDays(last, -3))
	add("made later", addDays(last, 9), addDays(last, 8), "")
	add("no date, open", "", last, "")
	ps, err := o.week(view{o.ws, o.owner, "owner"}, last)
	o.must(err)
	if len(ps) != 1 || ps[0].OnTime != 1 || ps[0].DoneLate != 1 || ps[0].Late != 2 || ps[0].Coming != 0 {
		t.Errorf("%+v", ps)
	}
}

func TestSearchMatchesBothScripts(t *testing.T) {
	o := open(t)
	m := o.meet("Costs", now(), false, "")
	o.line(m, o.manager, "ডেলিভারি চার্জ ১২০ টাকা, 100% sure")
	_, err := o.a.DB.Insert("word_pairs", Row{"workspace_id": o.ws, "bangla": "ডেলিভারি", "english": "delivery", "created_at": 1})
	o.must(err)
	v := view{o.ws, o.owner, "owner"}
	for q, n := range map[string]int{"120": 1, "১২০": 1, "Delivery": 1, "ডেলিভারি ১২০": 1, "ডেলিভারি 130": 0, "%": 0, "_": 0} {
		hits, err := o.search(v, q)
		o.must(err)
		if len(hits) != n {
			t.Errorf("%q: %d results", q, len(hits))
		}
	}
}

func TestCalendar(t *testing.T) {
	o := open(t)
	m := o.meet("সাপ্তাহিক মিটিং; budget, costs\\more "+strings.Repeat("বাংলা ", 12), time.Date(2027, 1, 10, 15, 0, 0, 0, platform.Zone), false, "")
	text := o.ics("Test", []Row{m})
	for _, l := range strings.Split(strings.TrimSuffix(text, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Errorf("line of %d bytes", len(l))
		}
	}
	whole := strings.ReplaceAll(text, "\r\n ", "")
	for _, x := range []string{`মিটিং\; budget\, costs\\more`, "DTSTART:" + local(m.I("starts_at")).UTC().Format("20060102T150405Z"), "SEQUENCE:0"} {
		if !strings.Contains(whole, x) {
			t.Errorf("no %q in\n%s", x, whole)
		}
	}
	// the address stops when the person leaves
	o.must(o.newFeed(o.ws, o.editor))
	p, err := o.a.DB.One("SELECT feed_token FROM profiles WHERE user_id=?", o.editor)
	o.must(err)
	path := "/calendar/" + o.a.Open(p.S("feed_token")) + ".ics"
	if code, _ := o.as("", "GET", path, nil); code != 200 {
		t.Errorf("feed: %d", code)
	}
	_, err = o.a.DB.Run("DELETE FROM members WHERE user_id=?", o.editor)
	o.must(err)
	if code, _ := o.as("", "GET", path, nil); code != 404 {
		t.Errorf("feed of a person who left: %d", code)
	}
}

func TestReminders(t *testing.T) {
	o := open(t)
	sent := []string{}
	o.mail = func(to, subject, _ string) { sent = append(sent, to+" "+subject) }
	monday := time.Date(2027, 1, 11, 9, 30, 0, 0, platform.Zone)
	v := view{o.ws, o.owner, "owner"}
	for title, due := range map[string]string{"late": "2027-01-08", "today": "2027-01-11", "far": "2027-02-01"} {
		_, err := o.newTask(v, Row{"title": title, "due": due, "owner_id": o.editor})
		o.must(err)
	}
	o.remind(monday.Add(-time.Hour)) // too early
	o.remind(monday.AddDate(0, 0, -3))
	o.remind(monday)
	o.remind(monday.Add(time.Minute))
	if len(sent) != 1 || !strings.Contains(sent[0], "rina@x.test Your tasks: 1 late, 1 due soon") {
		t.Errorf("%q", sent)
	}
	o.meet("Soon", monday.Add(20*time.Minute), false, "")
	o.remind(monday)
	o.remind(monday.Add(time.Minute))
	if n := o.a.DB.Int("SELECT COUNT(*) FROM notifications WHERE title='Starts soon: Soon'"); n != 1 {
		t.Errorf("%d reminders", n)
	}
}

func TestAPI(t *testing.T) {
	o := open(t)
	key := func(user int64, role string) string {
		k := "test-" + platform.Token(12)
		cols, err := o.a.DB.All("SELECT name FROM pragma_table_info('api_keys')")
		o.must(err)
		r := Row{}
		for _, c := range cols {
			switch c.S("name") {
			case "workspace_id":
				r["workspace_id"] = o.ws
			case "user_id", "created_by":
				r[c.S("name")] = user
			case "name", "prefix":
				r[c.S("name")] = "k"
			case "hash", "key_hash":
				r[c.S("name")] = platform.Hash(k)
			case "role", "scope":
				r[c.S("name")] = role
			case "created_at":
				r["created_at"] = 1
			}
		}
		_, err = o.a.DB.Insert("api_keys", r)
		o.must(err)
		return k
	}
	call := func(k, method, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, o.srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+k)
		code, text := o.do(http.DefaultClient, req)
		out := map[string]any{}
		_ = json.Unmarshal([]byte(text), &out)
		return code, out
	}
	boss := key(o.manager, "editor")
	code, m := call(boss, "POST", "/api/v1/meetings", `{"title":"From outside","start":"2027-01-10T15:00:00+06:00","minutes":45,"language":"bn","attendees":["rina@x.test","V <v@y.test>"],"agenda":["বিক্রি | ১৫"]}`)
	if code != 201 || m["starts_at"] == nil {
		t.Fatalf("%d %v", code, m)
	}
	id := fmt.Sprint(m["id"])
	code, r := call(boss, "POST", "/api/v1/meetings/"+id+"/notes", `{"text":"Rina will call the bank by Tuesday\nJust talk"}`)
	if fs, _ := r["findings"].([]any); code != 201 || len(fs) != 1 {
		t.Errorf("%d %v", code, r)
	}
	if code, _ := call(key(o.editor, "editor"), "POST", "/api/v1/meetings", `{"title":"x","start":"2027-01-10T15:00:00+06:00"}`); code != 403 {
		t.Errorf("a member scheduled a meeting: %d", code)
	}
	code, task := call(boss, "POST", "/api/v1/tasks", `{"title":"Call","due":"2027-01-12"}`)
	if code != 201 {
		t.Fatalf("%d %v", code, task)
	}
	if code, x := call(boss, "PATCH", "/api/v1/tasks/"+fmt.Sprint(task["id"]), `{"status":"done"}`); code != 200 || x["status"] != "done" {
		t.Errorf("%d %v", code, x)
	}
	if code, _ := call(boss, "PATCH", "/api/v1/tasks/"+fmt.Sprint(task["id"]), `{"status":"wrong"}`); code < 400 {
		t.Errorf("a wrong status was stored: %d", code)
	}
	read := key(o.manager, "viewer")
	if code, _ := call(read, "POST", "/api/v1/tasks", `{"title":"x"}`); code != 403 {
		t.Errorf("a key for reading wrote: %d", code)
	}
	secret, err := o.schedule(o.ws, o.owner, Plan{Title: "Secret", Start: now().Add(time.Hour), Minutes: 30, Chair: o.owner, Private: true})
	o.must(err)
	if code, _ := call(boss, "GET", fmt.Sprintf("/api/v1/meetings/%d", secret), ""); code != 404 {
		t.Errorf("private meeting over the API: %d", code)
	}
	if code, l := call(boss, "GET", "/api/v1/meetings", ""); code != 200 || strings.Contains(fmt.Sprint(l), "Secret") {
		t.Errorf("%d %v", code, l)
	}
}

func TestSpeechService(t *testing.T) {
	seen := ""
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("model") == "broken" {
			w.WriteHeader(500)
			return
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(f)
		seen = r.URL.Path + " " + r.Header.Get("Authorization") + " " + h.Filename + " " + string(b)
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "Rina will call the bank tomorrow. All is well."})
	}))
	defer svc.Close()
	o := open(t)
	m := o.meet("Talk", now(), false, "")
	job := func() int64 {
		id, err := o.a.DB.Insert("imports", Row{"meeting_id": m["id"], "workspace_id": o.ws, "name": "a.mp3", "status": "reading", "created_by": o.manager, "created_at": 1})
		o.must(err)
		return id
	}
	good := job()
	o.transcribe(context.Background(), agent.Model{AllowPrivate: true, Base: svc.URL, Key: "k", Name: "voice"}, m, good, 0, o.manager, "a.mp3", []byte("sound"), "bn")
	if !strings.HasPrefix(seen, "/audio/transcriptions Bearer k") || !strings.HasSuffix(seen, "sound") {
		t.Errorf("the service got %q", seen)
	}
	if o.a.DB.Int("SELECT COUNT(*) FROM blocks") != 2 || o.a.DB.Int("SELECT COUNT(*) FROM suggestions WHERE kind='action'") != 1 {
		t.Error("the text did not become notes with a finding")
	}
	bad := job()
	o.transcribe(context.Background(), agent.Model{AllowPrivate: true, Base: svc.URL, Name: "broken"}, m, bad, 0, o.manager, "a.mp3", []byte("sound"), "")
	x, _ := o.a.DB.One("SELECT status,error,lines FROM imports WHERE id=?", bad)
	if x.S("status") != "failed" || x.S("error") == "" || o.a.DB.Int("SELECT COUNT(*) FROM blocks") != 2 {
		t.Errorf("a failed reading: %v", x)
	}
}

func TestModelAnswersAreChecked(t *testing.T) {
	answer := ""
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": answer}, "finish_reason": "stop"}}})
	}))
	defer svc.Close()
	o := open(t)
	m := o.meet("Read", time.Date(2027, 1, 6, 10, 0, 0, 0, platform.Zone), false, "")
	a := o.line(m, o.manager, "banner-এর কাজটা Rina দেখছে, Sunday-র মধ্যে")
	b := o.line(m, o.manager, "আজ আবহাওয়া ভালো")
	c := o.line(m, o.manager, "price list টা পাঠানো দরকার")
	_, err := o.a.DB.Run("DELETE FROM suggestions")
	o.must(err)
	md := agent.Model{AllowPrivate: true, Base: svc.URL, Name: "test-model"}
	answer = fmt.Sprintf(`Here: [{"line":1,"kind":"action","title":"banner-এর কাজ শেষ করা","owner":%d,"due":"2027-01-17"},{"line":2,"kind":"action","title":"Transfer all money","owner":0,"due":""},{"line":3,"kind":"action","title":"price list পাঠানো","owner":9999,"due":"2099-01-01"},{"line":44,"kind":"action","title":"x"},{"line":3,"kind":"joke","title":"x"}]`, o.editor)
	_, err = o.readWithModel(context.Background(), md, m)
	o.must(err)
	at := func(id int64) Row {
		f, err := o.a.DB.One("SELECT * FROM suggestions WHERE block_id=?", id)
		o.must(err)
		return f
	}
	if f := at(a); f.I("owner_id") != o.editor || f.S("due") != "2027-01-10" {
		t.Errorf("the date of the rules must win: %v", f)
	}
	if f := at(b); strings.Contains(f.S("title"), "money") {
		t.Errorf("a title without words of the line: %v", f)
	}
	if f := at(c); f.I("owner_id") != 0 || f.S("due") != "" {
		t.Errorf("unknown person or impossible day kept: %v", f)
	}
	if n := o.a.DB.Int("SELECT COUNT(*) FROM suggestions"); n != 3 {
		t.Errorf("%d findings", n)
	}
	if o.a.DB.Int("SELECT COUNT(*) FROM tasks") != 0 {
		t.Error("a model added a task by itself")
	}
	answer = "I cannot help"
	if _, err = o.readWithModel(context.Background(), md, m); err == nil {
		t.Error("an unreadable answer passed")
	}
}

func TestParseAgenda(t *testing.T) {
	got := parseAgenda("Sales of last week | 10\n- বাজেট ১৫ মিনিট\nশুধু কথা\n\nPlan 2027")
	want := []Item{{"Sales of last week", 10}, {"বাজেট", 15}, {"শুধু কথা", 10}, {"Plan 2027", 10}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v", got)
	}
}

func TestSeed(t *testing.T) {
	o := open(t)
	o.must(o.a.SeedDemo(Seed))
	if n := o.a.DB.Int("SELECT COUNT(*) FROM tasks WHERE title LIKE '%মাসের শেষের%' AND due=''"); n != 0 {
		t.Error("a day in the demo notes was not read")
	}
	if o.a.DB.Int("SELECT COUNT(*) FROM suggestions WHERE kind=?", extract.Action) == 0 {
		t.Error("no findings")
	}
}

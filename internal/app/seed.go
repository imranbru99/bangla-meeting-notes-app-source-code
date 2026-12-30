package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/extract"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
)

// said is a line of a demo meeting: the agenda item, who wrote it, the text and what it was marked as.
type said struct {
	item int
	by   int64
	text string
	kind string
}

type seeder struct {
	*service
	ws, owner int64
	err       error
}

func (s *seeder) try(err error) {
	if s.err == nil {
		s.err = err
	}
}

func (s *seeder) run(q string, args ...any) {
	if s.err == nil {
		_, s.err = s.a.DB.Run(q, args...)
	}
}

func (s *seeder) load(id int64) Row {
	m, err := s.a.DB.One("SELECT * FROM meetings WHERE id=?", id)
	s.try(err)
	return m
}

func (s *seeder) meet(p Plan) int64 {
	if s.err != nil {
		return 0
	}
	id, err := s.schedule(s.ws, s.owner, p)
	s.try(err)
	return id
}

func (s *seeder) write(m Row, lines []said) {
	items, err := s.agenda(m.I("id"))
	s.try(err)
	for i, l := range lines {
		if s.err != nil {
			return
		}
		item := int64(0)
		if l.item > 0 && l.item <= len(items) {
			item = items[l.item-1].I("id")
		}
		id, err := s.addLine(m, Row{"text": l.text, "agenda_id": item, "created_by": l.by}, 0)
		s.try(err)
		if l.kind != "" && err == nil {
			s.try(s.markLine(m, id, l.kind))
		}
		at := m.I("starts_at") + int64(i+1)*200
		s.run("UPDATE blocks SET created_at=?,updated_at=? WHERE id=?", at, at, id)
	}
}

// confirm accepts the findings of a meeting as they were read, except those with one of the words in them.
func (s *seeder) confirm(m Row, by int64, keep ...string) {
	fs, err := s.a.DB.All("SELECT * FROM suggestions WHERE meeting_id=? AND status='open' ORDER BY id", m.I("id"))
	s.try(err)
next:
	for _, f := range fs {
		for _, k := range keep {
			if strings.Contains(f.S("title"), k) {
				continue next
			}
		}
		if s.err != nil {
			return
		}
		id, err := s.accept(view{s.ws, by, "owner"}, f, f.S("title"), f.I("owner_id"), f.S("due"), "normal")
		s.try(err)
		if id > 0 {
			s.run("UPDATE tasks SET created_at=?,updated_at=? WHERE id=?", m.I("starts_at")+2400, m.I("starts_at")+2400, id)
		}
	}
}

func (s *seeder) hold(id, chair int64, lines []said, absent ...int64) Row {
	m := s.load(id)
	if s.err != nil {
		return m
	}
	s.try(s.start(m, chair))
	s.run("UPDATE meetings SET started_at=starts_at+120 WHERE id=?", id)
	s.write(m, lines)
	s.run("UPDATE attendees SET present='present' WHERE meeting_id=?", id)
	for _, u := range absent {
		s.run("UPDATE attendees SET present='absent' WHERE meeting_id=? AND user_id=?", id, u)
	}
	return s.load(id)
}

func (s *seeder) end(m Row) Row {
	if s.err != nil {
		return m
	}
	_, err := s.finish(m)
	s.try(err)
	s.run("UPDATE meetings SET ended_at=starts_at+minutes*60-180 WHERE id=?", m.I("id"))
	s.run("UPDATE agenda SET spent=minutes*60+(id*97%5-2)*60 WHERE meeting_id=?", m.I("id"))
	return s.load(m.I("id"))
}

// seal approves the minutes with a time in the past.
func (s *seeder) seal(m Row, by int64) {
	if s.err != nil {
		return
	}
	n, err := s.approve(m, by, m.I("rev"))
	s.try(err)
	d, err := s.version(m, n)
	s.try(err)
	d.ApprovedAt = min(platform.Now(), m.I("ended_at")+2700)
	b, _ := json.Marshal(d)
	s.run("UPDATE minutes SET data=?,approved_at=? WHERE meeting_id=? AND version=?", string(b), d.ApprovedAt, m.I("id"), n)
}

// done closes the task whose title contains the words, on a day counted from today.
func (s *seeder) done(words string, day int) {
	t, err := s.a.DB.One("SELECT * FROM tasks WHERE workspace_id=? AND title LIKE ? AND status<>'done'", s.ws, "%"+words+"%")
	s.try(err)
	if t == nil {
		s.try(fmt.Errorf("demo data: no task with %q", words))
		return
	}
	at := midnight(addDays(today(), day)) + 15*3600
	s.run("UPDATE tasks SET status='done',done_at=?,updated_at=? WHERE id=?", at, at, t.I("id"))
	s.run("INSERT INTO task_notes(task_id,workspace_id,user_id,event,body,created_at) VALUES(?,?,?,'status','done',?)", t.I("id"), s.ws, t.I("owner_id"), at)
}

// Seed adds a fictional company with several weeks of meetings, relative to today.
func Seed(a *platform.App, ws, owner int64) error {
	s := &seeder{service: &service{a: a, mail: func(string, string, string) {}, guests: newLobby()}, ws: ws, owner: owner}
	s.run("UPDATE workspaces SET name='Shorobor Home Textiles' WHERE id=?", ws)
	who := map[string]int64{}
	for _, p := range [][4]string{{"owner", "Nasrin Sultana", "নাসরিন, নাসরিন আপা", "en"}, {"manager", "Karim Uddin", "করিম, করিম ভাই, Karim bhai", "bn"}, {"editor", "Rina Akter", "রিনা, রিনা আপা, Rina apa", "bn"}, {"viewer", "Tanvir Hasan", "তানভীর, Tanvir bhai", "en"}} {
		id := a.DB.Int("SELECT id FROM users WHERE email=?", p[0]+"@demo.test")
		who[p[0]] = id
		s.run("UPDATE users SET name=?,lang=? WHERE id=?", p[1], p[3], id)
		s.run("INSERT INTO profiles(workspace_id,user_id,names) VALUES(?,?,?)", ws, id, p[2])
	}
	for _, p := range [][4]string{{"sohel", "Sohel Rana", "সোহেল, sohel bhai", "bn"}, {"mitu", "Mitu Das", "মিতু, মিতু দি", "bn"}} {
		id, err := a.CreateUser(p[1], p[0]+"@demo.test", "demo-pass-2026", "user")
		s.try(err)
		s.try(a.AddMember(ws, id, "editor"))
		who[p[0]] = id
		s.run("UPDATE users SET lang=? WHERE id=?", p[3], id)
		s.run("INSERT INTO profiles(workspace_id,user_id,names) VALUES(?,?,?)", ws, id, p[2])
	}
	karim, rina, sohel, mitu, tanvir := who["manager"], who["editor"], who["sohel"], who["mitu"], who["viewer"]
	for _, r := range []Row{
		{"name": "সাপ্তাহিক মিটিং", "goal": "গত সপ্তাহের কাজ দেখা, নতুন কাজ ভাগ করা", "items": "গত সপ্তাহের কাজ | 10\nসমস্যা ও সিদ্ধান্ত | 20\nএই সপ্তাহের কাজ | 15"},
		{"name": "Supplier meeting", "goal": "Agree on price, quantity and delivery", "items": "Open orders | 10\nPrice and quality | 20\nNext delivery | 10"},
		{"name": "Project kick-off", "goal": "Everybody knows the goal, their part and the dates", "items": "Goal and scope | 15\nWho does what | 15\nDates and risks | 15\nOpen questions | 10"},
	} {
		r["workspace_id"], r["created_at"] = ws, platform.Now()
		_, err := a.DB.Insert("agenda_templates", r)
		s.try(err)
	}
	for _, p := range [][2]string{{"ডেলিভারি", "delivery"}, {"বিক্রি", "sales"}, {"বাজেট", "budget"}, {"সিদ্ধান্ত", "decision"}, {"সরবরাহকারী", "supplier"}, {"দাম", "price"}} {
		_, err := a.DB.Insert("word_pairs", Row{"workspace_id": ws, "bangla": p[0], "english": p[1], "created_at": platform.Now()})
		s.try(err)
	}

	// the weekly meeting: three past ones, one that runs now, six to come
	begin := now().Add(-22 * time.Minute).Truncate(5 * time.Minute)
	sales := s.meet(Plan{Title: "সাপ্তাহিক সেলস মিটিং", Goal: "গত সপ্তাহের বিক্রি দেখা আর এই সপ্তাহের কাজ ভাগ করা", Place: "মিটিং রুম, ৩য় তলা", Lang: "bn", Start: begin.AddDate(0, 0, -21), Minutes: 45, Chair: karim, People: []int64{owner, karim, rina, sohel, mitu}, Rule: "weekly",
		Agenda: []Item{{"গত সপ্তাহের বিক্রি", 10}, {"Online order আর ডেলিভারি", 15}, {"Showroom ও stock", 10}, {"নতুন বিষয়", 10}}})
	if s.err != nil {
		return s.err
	}
	series := s.load(sales).I("series_id")
	week := func(n int) int64 {
		return a.DB.Int("SELECT id FROM meetings WHERE series_id=? ORDER BY starts_at LIMIT 1 OFFSET ?", series, n)
	}
	m := s.hold(week(0), karim, []said{
		{1, karim, "অনলাইনে ৩১২টি অর্ডার, showroom-এ ৯৮টি। আগের সপ্তাহের চেয়ে একটু কম।", ""},
		{1, rina, "Return এসেছে ১৪টি, বেশির ভাগই ভুল size-এর জন্য।", ""},
		{2, karim, "সিদ্ধান্ত হলো, ঢাকার বাইরে delivery charge ১২০ টাকা হবে।", ""},
		{2, rina, "রিনা আপা বৃহস্পতিবারের মধ্যে তিনটি courier-এর rate নিয়ে তুলনা করবেন।", ""},
		{3, sohel, "সোহেল ৭ দিনের মধ্যে showroom-এর নতুন signboard-এর design শেষ করবে।", ""},
		{3, mitu, "মিতু আগামীকালের মধ্যে size chart ছাপিয়ে showroom-এ দেবে।", ""},
		{4, owner, "Eid collection-এর budget কত হবে?", "question"},
	}, sohel)
	s.confirm(m, karim)
	s.seal(s.end(m), karim)
	s.done("size chart", -20)
	s.done("courier-এর rate", -16)
	s.run("UPDATE blocks SET state='answered',answer='৪ লাখ টাকা। পরের মিটিংয়ে ঠিক হয়েছে।' WHERE meeting_id=? AND kind='question'", m.I("id"))

	m = s.hold(week(1), karim, []said{
		{1, karim, "অনলাইনে ৩৫৮টি অর্ডার, showroom-এ ১০৪টি।", ""},
		{1, mitu, "Size chart দেওয়ার পর return কমে ৬টি হয়েছে।", ""},
		{2, rina, "নতুন courier ঢাকার বাইরে দুই দিনে পৌঁছে দেবে বলেছে।", ""},
		{2, karim, "We decided to try the new courier for one month.", ""},
		{2, rina, "রিনা আপা ৩ দিনের মধ্যে courier-এর সঙ্গে চুক্তি সই করাবেন।", ""},
		{3, sohel, "মিতু ৫ দিনের মধ্যে বেডশিটের stock count শেষ করবে।", ""},
		{4, owner, "সিদ্ধান্ত হলো, Eid collection-এর budget ৪ লাখ টাকা।", ""},
		{4, karim, "করিম ভাই ১০ দিনের মধ্যে Eid-এর কাপড়ের জন্য supplier-এর সঙ্গে দাম ঠিক করবেন।", ""},
	})
	s.confirm(m, karim)
	s.seal(s.end(m), karim)
	s.done("চুক্তি সই", -11)
	s.done("stock count", -7)

	m = s.hold(week(2), karim, []said{
		{1, karim, "অনলাইনে ৪০১টি অর্ডার, showroom-এ ৯১টি।", ""},
		{2, rina, "নতুন courier-এর ৯৪% ডেলিভারি সময়মতো হয়েছে।", ""},
		{2, rina, "Rina will send the list of late deliveries to the courier within 2 days", ""},
		{3, sohel, "সিদ্ধান্ত হলো, showroom শুক্রবার বিকাল ৩টা থেকে খোলা থাকবে।", ""},
		{3, mitu, "সোহেল ৬ দিনের মধ্যে শুক্রবারের roster বানাবে।", ""},
		{4, owner, "মিতু ৯ দিনের মধ্যে Eid collection-এর ছবি তোলার photographer ঠিক করবে।", ""},
		{4, karim, "Gift wrap কি আলাদা টাকা নিয়ে করব?", ""},
	}, owner)
	s.confirm(m, karim)
	s.seal(s.end(m), karim)
	s.done("late deliveries", -5)
	s.done("roster", 0)

	// the live one
	m = s.hold(week(3), karim, []said{
		{1, karim, "অনলাইনে ৪২৬টি অর্ডার, showroom-এ ১১৭টি। শুক্রবারের বিক্রি ভালো।", ""},
		{1, mitu, "সবচেয়ে বেশি বিক্রি নকশি কাঁথার কাজ করা কুশন কভার।", ""},
		{2, karim, "সিদ্ধান্ত হলো, নতুন courier-এর সঙ্গে আরও ছয় মাস কাজ করব।", ""},
		{2, rina, "রিনা আপা রবিবারের মধ্যে courier-এর কাছে bulk rate-এর quotation চাইবেন।", ""},
		{2, sohel, "Sohel next Monday-র মধ্যে website-এ delivery time update করবে।", ""},
		{2, rina, "Cash on delivery-তে advance নেওয়া হবে কি?", ""},
	})
	fs, err := a.DB.All("SELECT * FROM suggestions WHERE meeting_id=? AND status='open' ORDER BY id", m.I("id"))
	s.try(err)
	for _, f := range fs {
		if f.S("kind") != extract.Action || f.I("owner_id") == rina {
			_, err := s.accept(view{ws, karim, "owner"}, f, f.S("title"), f.I("owner_id"), f.S("due"), "high")
			s.try(err)
		}
	}
	items, err := s.agenda(m.I("id"))
	s.try(err)
	if s.err != nil {
		return s.err
	}
	s.run("UPDATE agenda SET spent=690 WHERE id=?", items[0].I("id"))
	s.run("UPDATE meetings SET started_at=?,item_id=?,item_since=? WHERE id=?", begin.Unix()+60, items[1].I("id"), platform.Now()-400, m.I("id"))
	s.run("UPDATE attendees SET present='late' WHERE meeting_id=? AND user_id=?", m.I("id"), sohel)
	s.run("UPDATE attendees SET present='' WHERE meeting_id=? AND user_id=?", m.I("id"), owner)

	// a meeting with a guest, imported from a transcript and waiting to be looked through
	at := func(day, hour, minute int) time.Time {
		t := now()
		return time.Date(t.Year(), t.Month(), t.Day()+day, hour, minute, 0, 0, platform.Zone)
	}
	web := s.meet(Plan{Title: "Website review with the agency", Goal: "Agree on the last changes before the Eid shop opens", Link: "https://meet.example.com/shorobor-web", Lang: "en", Start: at(-1, 15, 0), Minutes: 60, Chair: owner, People: []int64{owner, rina, sohel, tanvir}, Guests: []Row{{"name": "Lamia Karim", "email": "lamia@agency.example"}}, Agenda: []Item{{"Product pages", 20}, {"Checkout", 20}, {"Dates", 15}}})
	m = s.hold(web, owner, nil)
	if s.err == nil {
		_, err = s.addLines(m, 0, sohel, "import", extract.Transcript(transcript))
		s.try(err)
	}
	s.end(m)
	s.run("INSERT INTO imports(meeting_id,workspace_id,name,status,lines,created_by,created_at) VALUES(?,?,'agency-call.vtt','done',?,?,?)", web, ws, a.DB.Int("SELECT COUNT(*) FROM blocks WHERE meeting_id=?", web), sohel, platform.Now()-3600)
	s.confirm(s.load(web), owner, "photos", "banner", "payment", "checkout", "স্ক্রিন", "launch", "page", "গিফট", "size")

	// looked through, waits for the approval of the owner
	stock := s.meet(Plan{Title: "গুদাম ও stock পর্যালোচনা", Goal: "Eid-এর আগে গুদামের জায়গা ঠিক করা", Place: "গুদাম, মিরপুর", Lang: "bn", Start: at(-2, 11, 0), Minutes: 40, Chair: owner, People: []int64{owner, karim, mitu}, Agenda: []Item{{"এখনকার stock", 15}, {"জায়গা ও rack", 15}, {"পরের ধাপ", 10}}})
	m = s.hold(stock, owner, []said{
		{1, mitu, "বেডশিট ১,২৪০ সেট, কুশন কভার ২,৩০০টি, পর্দা ৪১০ সেট।", ""},
		{1, mitu, "পুরনো পর্দার ৬০ সেট এক বছর ধরে পড়ে আছে।", ""},
		{2, owner, "সিদ্ধান্ত হলো, পুরনো পর্দা ৩০% ছাড়ে বিক্রি হবে।", ""},
		{2, karim, "করিম ভাই ৫ দিনের মধ্যে দুটি নতুন rack-এর দাম নেবেন।", ""},
		{3, owner, "মিতু মাসের শেষের মধ্যে পুরো stock software-এ তুলবে।", ""},
	})
	s.confirm(m, owner)
	s.end(m)

	s.meet(Plan{Title: "Eid campaign planning", Goal: "Final list of offers, photos and posts", Place: "মিটিং রুম, ৩য় তলা", Lang: "bn", Start: at(1, 16, 0), Minutes: 60, Chair: rina, People: []int64{owner, rina, sohel, mitu}, Agenda: []Item{{"Offer ও ছাড়", 20}, {"ছবি ও ভিডিও", 15}, {"Facebook post-এর তারিখ", 15}}})
	s.meet(Plan{Title: "Eid shop launch call", Goal: "Last check with the agency", Link: "https://meet.example.com/shorobor-launch", Lang: "en", Start: at(4, 12, 30), Minutes: 30, Chair: owner, People: []int64{owner, sohel, tanvir}, Agenda: []Item{{"Open points", 15}, {"Go or no go", 10}}})
	s.meet(Plan{Title: "বেতন ও পদোন্নতি", Goal: "আগামী বছরের বেতন", Lang: "bn", Start: at(2, 17, 0), Minutes: 45, Private: true, Chair: owner, People: []int64{owner, karim}, Agenda: []Item{{"বেতনের কাঠামো", 25}, {"পদোন্নতি", 15}}})
	s.meet(Plan{Title: "Monthly numbers", Goal: "Sales, cost and cash", Lang: "en", Start: at(6, 11, 0), Minutes: 60, Chair: owner, People: []int64{owner, karim, rina}, Rule: "monthly", Agenda: []Item{{"Sales and returns", 20}, {"Cost", 20}, {"Cash and open bills", 15}}})
	off := s.meet(Plan{Title: "Photographer interview", Lang: "en", Start: at(3, 10, 0), Minutes: 30, Chair: rina, People: []int64{rina, mitu}, Agenda: []Item{{"Portfolio", 20}}})
	s.run("UPDATE meetings SET status='cancelled',seq=1 WHERE id=?", off)
	s.run("UPDATE attendees SET rsvp=CASE user_id%3 WHEN 0 THEN 'yes' WHEN 1 THEN 'maybe' ELSE '' END WHERE workspace_id=? AND meeting_id IN(SELECT id FROM meetings WHERE status='planned')", ws)

	// tasks without a meeting, work in progress and comments
	v := view{ws, owner, "owner"}
	for _, r := range []Row{
		{"title": "ট্রেড লাইসেন্স নবায়ন", "owner_id": karim, "due": addDays(today(), 9), "priority": "high"},
		{"title": "Order packaging tape and boxes", "owner_id": owner, "due": today(), "priority": "normal"},
		{"title": "Compare two accounting programs", "owner_id": owner, "due": addDays(today(), 12), "priority": "low"},
		{"title": "Showroom-এর AC servicing", "owner_id": 0, "due": addDays(today(), 5), "priority": "normal"},
		{"title": "Send the logo files in SVG", "owner_id": tanvir, "due": addDays(today(), 2), "priority": "normal"},
	} {
		if s.err == nil {
			_, err := s.newTask(v, r)
			s.try(err)
		}
	}
	s.run("UPDATE tasks SET status='doing' WHERE workspace_id=? AND (title LIKE '%supplier%' OR title LIKE '%photographer%' OR title LIKE '%rack%')", ws)
	if t := a.DB.Int("SELECT id FROM tasks WHERE workspace_id=? AND title LIKE '%signboard%'", ws); t > 0 {
		for i, n := range []Row{{"user_id": sohel, "body": "দুটি design পেয়েছি। প্রথমটার লেখা ছোট, দূর থেকে পড়া যায় না।"}, {"user_id": karim, "body": "তাহলে দ্বিতীয়টা নাও। মাপটা showroom-এ গিয়ে একবার মিলিয়ে নিও।"}, {"user_id": sohel, "body": "ঠিক আছে, এই সপ্তাহে final করব।"}} {
			n["task_id"], n["workspace_id"], n["created_at"] = t, ws, platform.Now()-int64(90000-i*21000)
			_, err := a.DB.Insert("task_notes", n)
			s.try(err)
		}
	} else {
		s.try(fmt.Errorf("demo data: the signboard task is missing"))
	}
	if last := s.load(week(2)); s.err == nil {
		_, err := s.share(last, karim, last.I("min_version"), 30, "bn")
		s.try(err)
	}
	s.run("DELETE FROM notifications WHERE user_id IN(SELECT user_id FROM members WHERE workspace_id=?)", ws)
	if s.err == nil {
		a.Notify(owner, "Minutes to approve: গুদাম ও stock পর্যালোচনা", fmt.Sprintf("/app/meetings/%d/minutes", stock))
		a.Notify(rina, "New task for you: courier-এর কাছে bulk rate-এর quotation চাওয়া", "/app/tasks")
	}
	return s.err
}

const transcript = `WEBVTT

00:00:05.000 --> 00:00:12.000
<v Nasrin Sultana>Product page গুলো আগে দেখি। Mobile-এ ছবি খুব ধীরে আসে।

00:00:14.000 --> 00:00:24.000
<v Tanvir Hasan>I will compress the photos and upload them again by Thursday.

00:00:31.000 --> 00:00:39.000
<v Sohel Rana>Size chart প্রতিটা product page-এ থাকবে, এটা কি final?

00:00:41.000 --> 00:00:48.000
<v Nasrin Sultana>হ্যাঁ, সিদ্ধান্ত হলো size chart প্রতিটা page-এ থাকবে।

00:01:10.000 --> 00:01:20.000
<v Rina Akter>Checkout-এ ফোন নম্বর দুবার চায়, customer বিরক্ত হয়।

00:01:22.000 --> 00:01:31.000
<v Nasrin Sultana>তানভীর, আপনি রবিবারের মধ্যে checkout form ছোট করে দেবেন।

00:01:40.000 --> 00:01:49.000
<v Sohel Rana>Sohel will test the mobile payment with a 10 taka order tomorrow.

00:02:05.000 --> 00:02:13.000
<v Rina Akter>আমি আগামী বুধবারের মধ্যে Eid banner-এর লেখা পাঠিয়ে দেব।

00:02:20.000 --> 00:02:28.000
<v Nasrin Sultana>We agreed to launch the Eid shop one week later than planned.

00:02:33.000 --> 00:02:40.000
<v Tanvir Hasan>Who will answer the chat messages on Friday?
`

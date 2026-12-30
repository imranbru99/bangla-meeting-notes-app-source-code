package extract

import (
	"strings"
	"testing"
	"time"
)

// thu is Thursday, 7 January 2027.
var thu = time.Date(2027, 1, 7, 15, 0, 0, 0, time.UTC)

var team = []Person{
	{1, []string{"Rina Akter", "রিনা", "রিনা আপা"}},
	{2, []string{"Karim Uddin", "করিম", "করিম ভাই"}},
	{3, []string{"Md. Sohel Rana", "সোহেল"}},
	{4, []string{"Nadia Islam", "নাদিয়া"}},
}

func TestDue(t *testing.T) {
	if thu.Weekday() != time.Thursday {
		t.Fatal("the reference day is wrong")
	}
	for text, want := range map[string]string{
		"আগামী রবিবার রিপোর্ট দেবে":      "2027-01-10",
		"রবিবারের মধ্যে পাঠাবে":          "2027-01-10",
		"রোববারে দেখা হবে":               "2027-01-10",
		"এই বৃহস্পতিবারের মধ্যে":         "2027-01-14", // said on a Thursday
		"আগামী সপ্তাহের মঙ্গলবার":        "2027-01-12",
		"শনিবার অফিস খোলা":               "2027-01-09",
		"কাল পাঠাবে":                     "2027-01-08",
		"কালকের মধ্যে জানাবেন":           "2027-01-08",
		"আগামীকাল দেবে":                  "2027-01-08",
		"পরশু জমা দেবে":                  "2027-01-09",
		"আজকের মধ্যে শেষ করতে হবে":       "2027-01-07",
		"আজই পাঠান":                      "2027-01-07",
		"৫ তারিখের মধ্যে ভাড়া দিতে হবে": "2027-02-05", // the 5th is over
		"১৫ তারিখের মধ্যে":               "2027-01-15",
		"আগামী মাসের ৫ তারিখের মধ্যে":    "2027-02-05",
		"৭ তারিখ":                        "2027-01-07",
		"৩১ তারিখের মধ্যে":               "2027-01-31",
		"১৫ জানুয়ারি":                   "2027-01-15",
		"১৫ই জানুয়ারির মধ্যে":           "2027-01-15",
		"১৫ জানুয়ারী ২০২৭":              "2027-01-15",
		"২০ ফেব্রুয়ারি, ২০২৭ এর মধ্যে":  "2027-02-20",
		"১৫/০১/২০২৭ এর মধ্যে":            "2027-01-15",
		"২০২৭-০১-২০":                     "2027-01-20",
		"৩ দিনের মধ্যে":                  "2027-01-10",
		"দুই সপ্তাহের মধ্যে":             "2027-01-21",
		"এই সপ্তাহের মধ্যে":              "2027-01-07",
		"আগামী সপ্তাহে জানাবে":           "2027-01-14",
		"মাসের শেষে বিল দেবে":            "2027-01-31",
		"আগামী মাসে":                     "2027-02-28",
		"by Friday":                      "2027-01-08",
		"by Thursday":                    "2027-01-14",
		"next Monday":                    "2027-01-11",
		"next Friday":                    "2027-01-15",
		"this Sunday":                    "2027-01-10",
		"tomorrow morning":               "2027-01-08",
		"the day after tomorrow":         "2027-01-09",
		"by 15 January":                  "2027-01-15",
		"by Jan 20th":                    "2027-01-20",
		"on the 5th of February":         "2027-02-05",
		"by the 12th":                    "2027-01-12",
		"in 10 days":                     "2027-01-17",
		"within two weeks":               "2027-01-21",
		"by end of month":                "2027-01-31",
		"by EOD":                         "2027-01-07",
		"next week":                      "2027-01-14",
		"Rina robibar er moddhe pathabe": "2027-01-10",
		"kalker moddhe":                  "2027-01-08",
		"20 tarikher moddhe":             "2027-01-20",
		"রিপোর্ট Friday-র মধ্যে":         "2027-01-08",
		"15 জানুয়ারির মধ্যে quotation":  "2027-01-15",
		"গতকাল মিটিং হয়েছে":             "",
		"গত রবিবার কথা হয়েছে":           "",
		"last Monday we met":             "",
		"৫ জন লোক লাগবে":                 "",
		"version 2.5 is ready":           "",
		"10-12 people came":              "",
		"৩০ দিন ধরে বন্ধ":                "",
		"31/02/2027":                     "",
		"on 3 January 2027 we started":   "",
		"we paid 15000 taka":             "",
		"অকাল বৃষ্টি":                    "",
	} {
		if got, w := Due(text, thu); got != want {
			t.Errorf("%q: got %q (%s), want %q", text, got, w, want)
		}
	}
}

func TestWeekdayArithmetic(t *testing.T) {
	names := []string{"রবিবার", "সোমবার", "মঙ্গলবার", "বুধবার", "বৃহস্পতিবার", "শুক্রবার", "শনিবার"}
	for off := range 370 {
		ref := thu.AddDate(0, 0, off)
		for d, n := range names {
			got, _ := Due("আগামী "+n, ref)
			day, err := time.Parse(dayForm, got)
			if err != nil {
				t.Fatal(n, ref, got)
			}
			gap := int(day.Sub(time.Date(ref.Year(), ref.Month(), ref.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
			if int(day.Weekday()) != d || gap < 1 || gap > 7 {
				t.Fatalf("%s from %s gives %s", n, ref.Format("Mon 2006-01-02"), got)
			}
			got, _ = Due("আগামী সপ্তাহের "+n, ref)
			day, _ = time.Parse(dayForm, got)
			sunday := ref.AddDate(0, 0, 7-int(ref.Weekday())).Format(dayForm)
			if int(day.Weekday()) != d || got < sunday {
				t.Fatalf("next week %s from %s gives %s", n, ref.Format("Mon 2006-01-02"), got)
			}
		}
	}
}

func TestMonthEnds(t *testing.T) {
	for _, x := range [][3]string{
		{"2027-01-30", "৩০ তারিখের মধ্যে", "2027-01-30"}, {"2027-01-31", "৩০ তারিখের মধ্যে", "2027-03-30"},
		{"2027-12-28", "৫ তারিখের মধ্যে", "2028-01-05"}, {"2027-12-28", "৫ জানুয়ারি", "2028-01-05"},
		{"2028-02-10", "২৯ তারিখের মধ্যে", "2028-02-29"}, {"2027-01-31", "in 1 month", "2027-02-28"},
		{"2027-02-10", "আগামী মাসের ৩১ তারিখ", "2027-03-31"}, {"2027-01-10", "আগামী মাসের ৩১ তারিখ", ""},
	} {
		ref, _ := time.Parse(dayForm, x[0])
		if got, _ := Due(x[1], ref); got != x[2] {
			t.Errorf("%s from %s: got %q, want %q", x[1], x[0], got, x[2])
		}
	}
}

func TestRead(t *testing.T) {
	for _, x := range []struct {
		text, kinds string
		owner       int64
		due         string
	}{
		{"রিনা আপা আগামী রবিবারের মধ্যে সাপ্লায়ারের কোটেশন পাঠাবেন", "action", 1, "2027-01-10"},
		{"করিম ভাই কাল ব্যাংকে যোগাযোগ করবেন।", "action", 2, "2027-01-08"},
		{"Karim will send the invoice by Friday", "action", 2, "2027-01-08"},
		{"সোহেল website-এর banner টা next Monday-র মধ্যে finalize করবে", "action", 3, "2027-01-11"},
		{"Rina to share the budget sheet with Karim", "action", 1, ""},
		{"রিনা করিমকে ফাইল পাঠাবে", "action", 1, ""},
		{"করিমকে ৫ তারিখের মধ্যে ভাড়া দিতে হবে", "action", 2, "2027-02-05"},
		{"Rina: I will call the printer tomorrow", "action", 1, "2027-01-08"},
		{"নাদিয়া: আমি কালকের মধ্যে ডিজাইন দেব", "action", 4, "2027-01-08"},
		{"নাদিয়া ডিজাইন দেখবে", "action", 4, ""}, // with the two-character য়
		{"Action (Sohel): fix the login page", "action", 3, ""},
		{"করণীয়: নতুন ব্যানার ছাপানো", "action", 0, ""},
		{"TODO: renew the trade licence by 20 January", "action", 0, "2027-01-20"},
		{"ট্রেড লাইসেন্স নবায়ন করতে হবে", "action", 0, ""},
		{"Rina kalker moddhe report pathabe", "action", 1, "2027-01-08"},
		{"We need to order 200 cartons", "action", 0, ""},
		{"Rina, can you send the list by Sunday?", "action", 1, "2027-01-10"},
		{"সিদ্ধান্ত হলো ঈদের আগে নতুন শোরুম খোলা হবে", "decision", 0, ""},
		{"We decided to stop the Chattogram campaign", "decision", 0, ""},
		{"Delivery charge ৮০ টাকা, সবাই একমত", "decision", 0, ""},
		{"সিদ্ধান্ত: করিম রবিবারের মধ্যে নতুন ড্রাইভার নেবে", "decision,action", 2, "2027-01-10"},
		{"দাম কত রাখা হবে?", "question", 0, ""},
		{"Who will pay for the hall?", "question", 0, ""},
		{"অফিসের নতুন ঠিকানা এখনো ঠিক হয়নি", "question", 0, ""},
		{"The launch date is not decided", "question", 0, ""},
		{"The market will grow", "", 0, ""},
		{"এবার বিক্রি ভালোভাবে বেড়েছে", "", 0, ""},
		{"হিসাব মিলেছে, সব ঠিক আছে", "", 0, ""},
		{"করিম আর যোগাযোগ করবেন না", "", 0, ""},
		{"Karim will not attend", "", 0, ""},
		{"Karim said sales went up last Sunday", "", 0, ""},
		{"The meeting will be on Sunday", "", 0, ""},
		{"গত রবিবার রিনা রিপোর্ট দিয়েছে", "", 0, ""},
		{"ok", "", 0, ""},
	} {
		got := Read(Line{Text: x.text}, thu, team)
		kinds := []string{}
		for _, it := range got {
			kinds = append(kinds, it.Kind)
			if it.Kind == Action && (it.Owner != x.owner || it.Due != x.due) {
				t.Errorf("%q: owner %d, due %q; want %d, %q", x.text, it.Owner, it.Due, x.owner, x.due)
			}
			if it.Title == "" || it.Why == "" {
				t.Errorf("%q: empty title or reason", x.text)
			}
		}
		if strings.Join(kinds, ",") != x.kinds {
			t.Errorf("%q: got %v (%+v), want %s", x.text, kinds, got, x.kinds)
		}
	}
}

func TestSharedNames(t *testing.T) {
	two := append([]Person{{9, []string{"Rina Parvin"}}}, team...)
	if it := Read(Line{Text: "Rina will send the file"}, thu, two); len(it) > 0 && it[0].Owner != 0 {
		t.Errorf("a name of two people was given to one: %+v", it)
	}
	if it := Read(Line{Text: "Rina Parvin will send the file"}, thu, two); len(it) != 1 || it[0].Owner != 9 {
		t.Errorf("the full name was not used: %+v", it)
	}
	if it := Read(Line{Text: "I will send the file tomorrow", Author: 4}, thu, team); len(it) != 1 || it[0].Owner != 4 {
		t.Errorf("the writer was not used: %+v", it)
	}
	if it := Read(Line{Text: "I will send the file tomorrow", Speaker: "Guest from outside", Author: 4}, thu, team); len(it) != 1 || it[0].Owner != 0 {
		t.Errorf("an unknown speaker was replaced: %+v", it)
	}
}

func TestNormal(t *testing.T) {
	if Normal("নাদিয়া") != Normal("নাদিয়া") || Normal("কো") != Normal("কে\u09beে"[:len("ক")]+"\u09c7\u09be") {
		t.Error("spellings of the same letter differ")
	}
	if Normal("২০২৭ Budget") != "2027 budget" {
		t.Error(Normal("২০২৭ Budget"))
	}
	if got := strings.Join(Words("বাজেট, ৫০,০০০ টাকা (Budget)"), "|"); got != "বাজেট|50|000|টাকা|budget" {
		t.Error(got)
	}
}

func TestTranscript(t *testing.T) {
	vtt := "WEBVTT\n\nNOTE made by a recorder\n\n1\n00:00:01.000 --> 00:00:04.000\n<v Rina Akter>আমি কালকের মধ্যে\n\n2\n00:00:04.000 --> 00:00:06.000\n<v Rina Akter>রিপোর্ট পাঠাব।</v>\n\n00:01:10.000 --> 00:01:12.000\n<v Karim Uddin>Thank you.\n"
	got := Transcript(vtt)
	if len(got) != 2 || got[0].Speaker != "Rina Akter" || got[0].Text != "আমি কালকের মধ্যে রিপোর্ট পাঠাব।" || got[0].At != "00:00:01" || got[1].At != "00:01:10" {
		t.Fatalf("vtt: %+v", got)
	}
	if it := Read(Line{Text: got[0].Text, Speaker: got[0].Speaker}, thu, team); len(it) != 1 || it[0].Owner != 1 || it[0].Due != "2027-01-08" {
		t.Errorf("task of a speaker: %+v", it)
	}
	srt := "1\r\n00:00:01,000 --> 00:00:03,000\r\nKarim: We decided to wait.\r\n\r\n2\r\n00:00:03,500 --> 00:00:05,000\r\n2027\r\n\r\n3\r\n00:00:05,500 --> 00:00:06,000\r\n2027\r\n"
	got = Transcript(srt)
	if len(got) != 2 || got[0].Text != "Karim: We decided to wait." || got[1].Text != "2027" {
		t.Errorf("srt: %+v", got)
	}
	if got = Transcript("এক\n\nদুই\n"); len(got) != 2 {
		t.Errorf("text: %+v", got)
	}
	if _, err := Decode([]byte{0xff, 0xfe, 0x95, 0x09}); err != nil {
		t.Error(err)
	}
	if s, _ := Decode([]byte{0xff, 0xfe, 0x95, 0x09}); s != "ক" {
		t.Errorf("utf-16: %q", s)
	}
	if _, err := Decode([]byte{0x41, 0xe9, 0x42}); err == nil {
		t.Error("old encodings must be refused")
	}
}

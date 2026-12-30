// Package app contains the product modules.
package app

import "github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"

// Brand is the product description used on every page. The texts are translated with web/i18n/bn.json.
var Brand = platform.Brand{
	Name: "Kajkotha", Tagline: "Meeting notes that turn into work, in Bangla and English",
	Description: "Kajkotha is a self-hosted meeting notes and task app for teams that work in Bangla and English. Write notes together, find tasks, owners and dates in mixed sentences, approve the minutes and follow every task to the end.",
	Repo:        "https://github.com/imranbru99/bangla-meeting-notes-app-source-code",
	Currency:    "৳", CurrencyCode: "BDT",
	Features: []platform.Feature{
		{Icon: "chat", Title: "Reads the way your team writes", Text: "“রিনা রবিবারের মধ্যে quotation পাঠাবে” becomes a task for Rina, due on Sunday. Built-in rules read Bangla, English, mixed sentences and Bangla in Latin letters."},
		{Icon: "users", Title: "One page, many pens", Text: "Everybody in the room writes on the same page. When two people change one line, both texts are kept until somebody chooses."},
		{Icon: "clock", Title: "An agenda with a clock", Text: "Each item has its minutes. The clock shows when a topic runs over, and the minutes record the time that was used."},
		{Icon: "check", Title: "You confirm, then it counts", Text: "Every task, decision and question that was found stands next to its line. A person checks the owner and the date and adds it."},
		{Icon: "swap", Title: "Open tasks come along", Text: "In a weekly or monthly meeting, unfinished tasks appear on the next agenda and show how often they were carried over."},
		{Icon: "lock", Title: "Minutes with an approval", Text: "The chair approves, the notes are locked and the version is stored. Print it, email it, share it by a link that expires, or copy it for a chat group."},
		{Icon: "flag", Title: "A register of decisions", Text: "What did we decide about the delivery charge? Search in Bangla or English and find the line, the meeting and the day."},
		{Icon: "chart", Title: "A report for each week", Text: "See per person what was done on time, what was done late and what is still open. The week starts on Sunday."},
		{Icon: "mic", Title: "Text, subtitles and recordings", Text: "Paste notes, upload a .txt, .vtt or .srt file, or connect a speech service to turn a recording into text."},
	},
	FAQ: []platform.QA{
		{Q: "Do I need an AI model or an API key?", A: "No. Tasks, owners, dates, decisions and questions are found by built-in rules on your own server. A connected language model can find more in freely written notes. Its answers are checked, and a person still confirms each one."},
		{Q: "Can we mix Bangla and English in one sentence?", A: "Yes. The rules are made for sentences such as “সোহেল website-এর banner next Monday-র মধ্যে finalize করবে”. Bangla digits, Bangla dates and Bangla in Latin letters are read as well."},
		{Q: "How does it know who রিনা আপা is?", A: "Under People and names you add the names that the team uses for each person, in any script. If a name fits two people, nobody is chosen and you pick the person."},
		{Q: "Can it write down what we say?", A: "There are two ways. A browser with speech recognition can take dictation in Bangla or English. The maker of the browser may process the sound. Or you upload a recording, which needs a speech service that you connect. Without one, the app says so and does not pretend."},
		{Q: "What can a guest see?", A: "Only the meetings they were invited to, with their notes, decisions and tasks, and the tasks that were given to them. The same rule applies to search, exports, the calendar address and the API."},
		{Q: "What does “আগামী রবিবার” mean here?", A: "The coming Sunday. “আগামী সপ্তাহের রবিবার” and “next Sunday” mean the one in the next week. The working week runs from Sunday to Thursday. You see the date before you confirm it."},
		{Q: "Can we use old files in SutonnyMJ?", A: "Not directly. Such fonts store Bangla as Latin letters. Convert the text to Unicode first, then paste or upload it."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Small team", Blurb: "For a team that meets once a week.", Limits: map[string]int64{"seats": 5, "meetings": 20, "readings": 5, "recordings": 3}, Perks: []string{"5 people", "20 new meetings a month", "5 readings by a model a month", "3 recordings a month"}},
		{Key: "team", Name: "Office", Blurb: "For an office with several teams.", Price: 95000, Limits: map[string]int64{"seats": 30, "meetings": 300, "readings": 200, "recordings": 60}, Perks: []string{"30 people", "300 new meetings a month", "200 readings by a model a month", "60 recordings a month"}},
		{Key: "group", Name: "Group", Blurb: "For companies and NGOs with branches.", Price: 280000, Limits: map[string]int64{"seats": -1, "meetings": -1, "readings": -1, "recordings": -1}, Perks: []string{"Any number of people", "Any number of meetings", "Any number of readings", "Any number of recordings"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/meetings", Label: "Meetings", Icon: "cal", Min: "viewer"}, {Href: "/app/tasks", Label: "Tasks", Icon: "check", Min: "viewer"}, {Href: "/app/decisions", Label: "Decisions", Icon: "flag", Min: "viewer"}, {Href: "/app/report", Label: "Weekly report", Icon: "chart", Min: "editor"}, {Href: "/app/search", Label: "Search", Icon: "search", Min: "viewer"},
		{Href: "/app/people", Label: "People and names", Icon: "chat", Min: "editor"}, {Href: "/app/agenda_templates", Label: "Agenda templates", Icon: "list", Min: "editor"}, {Href: "/app/word_pairs", Label: "Word pairs", Icon: "swap", Min: "editor"},
	},
	Metrics: map[string]string{"meetings": "new meetings", "readings": "readings by a model", "recordings": "recordings"},
	Roles:   map[string]string{"owner": "Owner", "manager": "Organiser", "editor": "Member", "viewer": "Guest"},
	RoleInfo: []platform.QA{
		{Q: "Owner", A: "Everything, including plan and payments. Sees private meetings and can approve minutes in place of the chair."},
		{Q: "Organiser", A: "Schedules and changes meetings, shares and sends minutes, manages people, templates, API keys and connections. Sees private meetings only when invited."},
		{Q: "Member", A: "Sees the meetings of the team and private ones they are invited to. Writes notes, runs the clock, confirms findings, works on tasks. As chair of a meeting, also changes it and approves its minutes."},
		{Q: "Guest", A: "Sees only the meetings they were invited to and the tasks that were given to them. Answers invitations, comments, and moves their own tasks."},
	},
	Privacy: []platform.QA{
		{Q: "Notes and minutes", A: "Notes are visible to the people described under the roles. A link to minutes can be opened by everybody who has it until it expires or is withdrawn."},
		{Q: "Recordings and dictation", A: "An uploaded recording is passed on to the speech service that the workspace connected, and is not stored here. Dictation uses the speech recognition of your browser. Its maker may process the sound on its own servers."},
	},
	About: []string{
		"In many offices in Bangladesh a meeting is spoken in Bangla, written in English and remembered in neither. The notes stay in one notebook, and on the next Sunday the same three tasks are discussed again.",
		"Kajkotha means talk about work. It takes the sentences as they are, half Bangla and half English, and keeps what matters: who does what until when, what was decided, and what is still open.",
		"It runs on your own server from one program file. The notes of your company stay with your company.",
	},
	DocsIntro: "Schedule meetings, hand in notes and work with tasks from your own software.",
	Post: platform.Post{Title: "Five minutes that save the next meeting", Summary: "End each meeting with a short round: who does what until when.",
		Body: "Many meetings end when the time is up. Everybody leaves with a different idea of what was agreed, and the next meeting starts with the question what became of it.\n\nKeep the last five minutes free. Read the tasks aloud, one after the other. Each task needs three things: a verb, one name and one day. “We should look at the website” is not a task. “সোহেল বুধবারের মধ্যে নতুন ব্যানার আপলোড করবে” is one.\n\nThen read the decisions aloud. If somebody shakes their head, it was not a decision yet. Write it down as an open question and put it on the next agenda.\n\nIn Kajkotha the review page shows both lists while everybody is still in the room. Whoever is named can correct the day at once."},
}

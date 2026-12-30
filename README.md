<p align="center"><img src="web/static/icon.svg" width="88" alt="Kajkotha icon: a red cloth notebook with a tick"></p>

<h1 align="center">Kajkotha: Bangla Meeting Notes App and Task Manager, Source Code in Go</h1>

<p align="center">Write the meeting in Bangla, English or both, and leave with a list of who does what until when. Self-hosted, one program, one database file.</p>

![Review page of the Bangla meeting notes app: each line of the notes stands beside the task, person and date that was found in it](docs/screenshots/review.jpg)

## What it does

Teams in Bangladesh talk in Bangla, write half of it in English, and lose most of it by the next meeting. Kajkotha (কাজকথা) is a meeting notes and task app made for that way of working.

- Several people write the notes at the same time. Every line is saved by itself.
- The app reads mixed sentences such as "রিনা আপা রবিবারের মধ্যে quotation পাঠাবেন" and proposes a task for Rina, due on Sunday.
- It understands Bangla digits, weekdays, "১৫ তারিখের মধ্যে", "next Monday-র মধ্যে", "মাসের শেষে" and "in ten days", counted from the day of the meeting.
- A person confirms each finding beside its source line. Nothing is added silently.
- The chair approves the minutes, which locks that version. Print it, share a link that expires, send it by email or copy it for a group chat.
- Unfinished tasks come back in the next meeting of the series.

The reading works with built-in rules, without any outside service. A language model and a speech service are optional.

## Screenshots

| Public site in English | Public site in Bangla |
|---|---|
| ![Home page in English with a sample of mixed Bangla and English meeting notes](docs/screenshots/home.jpg) | ![Home page of the Bangla meeting minutes software in Bangla](docs/screenshots/home-bangla.jpg) |
| **Today** | **Live meeting room** |
| ![Dashboard with meetings today, own tasks, approvals and findings to confirm](docs/screenshots/dashboard.jpg) | ![Live meeting room in Bangla with agenda timer, marked decisions, tasks and attendance](docs/screenshots/meeting-room.jpg) |
| **Plan, agenda and carried tasks** | **Task board** |
| ![Meeting plan with agenda minutes, invitations and unfinished tasks of earlier meetings](docs/screenshots/meeting-plan.jpg) | ![Task board with open, doing and done columns and Bangla task titles](docs/screenshots/tasks.jpg) |
| **Weekly report per person** | **Search in both languages** |
| ![Weekly report that shows tasks done on time, done late and still late for each person](docs/screenshots/weekly-report.jpg) | ![Search for a Bangla word that also finds the English word delivery](docs/screenshots/search.jpg) |
| **People and their names** | **Approved minutes in Bangla** |
| ![List of people with their Bangla names and a field to try a sentence](docs/screenshots/people.jpg) | ![Approved and locked meeting minutes in Bangla with decisions and a task table](docs/screenshots/minutes.jpg) |

<p align="center"><img src="docs/screenshots/mobile-room.jpg" width="300" alt="Meeting notes in Bangla on a phone"></p>

## From talk to finished work

1. **Plan.** Set the day, the agenda with minutes per item, the people, a room or a call link. A meeting can repeat weekly, every two weeks or monthly.
2. **Write together.** Type in the live room, dictate in the browser, paste text, or upload a `.txt`, `.vtt` or `.srt` transcript. Mark a line as decision, task or question with one key.
3. **Confirm.** The review page shows each finding with its line. Correct the person or the day, then add it.
4. **Approve and send.** The chair approves the exact text on the screen. If somebody changed a line in the meantime, the app asks the chair to read it again.
5. **Follow up.** People get reminders on working mornings, from Sunday to Thursday. The next meeting opens with what is still not done.

## Modules

| Module | What it covers |
|---|---|
| Meetings | Agenda, series, private meetings, invitations and answers, visitors without an account, cancel one or all later |
| Live room | Shared notes line by line, conflict handling, timer per agenda item, attendance, dictation in Bangla and English |
| Import | Pasted text, `.txt`, `.vtt`, `.srt`, and recordings when a speech service is connected |
| Review | Tasks, owners, due dates, decisions and open questions beside their source |
| Tasks | Board and list, priority, comments, own tasks, tasks without owner, CSV export |
| Minutes | Bangla or English, print layout, versions with lock, expiring links, email, text for chat groups |
| Decisions | Register of decisions and open questions, with their state |
| Search | Bangla and English digits and spellings, plus word pairs such as ডেলিভারি and delivery |
| Weekly report | On time, late and still open per person, print and CSV |
| People and names | Nicknames in any script, so that "রিনা আপা" and "Rina" are one person |
| Agenda templates | Ready agendas for repeated kinds of meetings |
| Calendar | `.ics` file per meeting and a private calendar address for the phone |

## Roles

| Role | Access |
|---|---|
| Owner | Everything, including plan and payments. Sees private meetings and can approve in place of the chair |
| Organiser | Schedules meetings, shares and sends minutes, manages people, templates, API keys and connections |
| Member | Writes notes, confirms findings, works on tasks. As chair, also changes and approves the meeting |
| Guest | Sees only meetings they were invited to and their own tasks. The same limit holds in search, exports, calendar and API |

Platform administrators and support staff have their own panel for users, workspaces, tickets, messages, invoices, posts, email and settings.

## Public pages and business features

Home, features, pricing, blog, questions, contact, API documentation, status, terms and privacy, all in Bangla and English except the API reference. Registration, password reset, team invitations, plans with limits, manual payments with approval, Stripe Checkout when keys are set, invoices, support tickets and an audit log are included.

## Real-time features

- Lines, marks, timer, attendance and the names of the people in the room appear for everybody at once, over server-sent events.
- Each line has a version. When two people change the same line, both texts are shown and the writer chooses. Neither text is overwritten silently.
- The task board, review page and notification counter refresh when somebody else changes something.
- Events carry no content. Each browser loads only what its user may see.

## Language model and speech service

Both are optional and work with any service that follows the OpenAI format, including one on your own network.

- **Model:** finds tasks that the rules miss. Its answer is checked: the line must exist, the person must be in the team, the day must be possible, and the title must share words with the line. A person still confirms it.
- **Speech:** recordings go to `/audio/transcriptions` of the connected service. Without one, the app says that it cannot read recordings.
- **Dictation:** uses the speech recognition of the browser. The app tells the user first that the browser vendor may process the sound.

## API

Create a key under **API keys**. The full reference is at `/docs`.

```sh
curl http://localhost:8080/api/v1/tasks \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"title":"রিনা courier-কে ফোন করবে","due":"2027-01-05"}'
```

Meetings, notes, tasks, decisions, search, agenda templates and word pairs are available. A key never sees more than the person who created it.

## Quick start

You need Go 1.27 or newer.

```sh
git clone https://github.com/imranbru99/bangla-meeting-notes-app-source-code.git
cd bangla-meeting-notes-app-source-code
go run . -demo
```

Open http://localhost:8080 and sign in with the password `demo-pass-2026`:

| Email | Role |
|---|---|
| `owner@demo.test` | Owner, English |
| `manager@demo.test` | Organiser, Bangla |
| `editor@demo.test` | Member, Bangla |
| `viewer@demo.test` | Guest |
| `admin@demo.test` | Platform administrator |
| `support@demo.test` | Support staff |

Use `-demo` only for a trial. The accounts and their password are public.

## Production

```sh
cp .env.example .env   # set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD
docker compose up -d
```

- Put a reverse proxy with HTTPS in front, for example Caddy or nginx, and set `TRUST_PROXY=true`. Turn off response buffering for `/app/live` and `/app/meetings/*/live`.
- Set the `SMTP_` values for invitations, minutes and password resets. Without them no email leaves the server.
- `TIMEZONE` is `Asia/Dhaka` unless you change it.
- Back up the data directory. It holds the database and the key that protects stored secrets.

## Technology

Go standard library for HTTP and templates, SQLite through a pure Go driver, plain JavaScript and CSS. No build step, no external fonts or scripts.

```text
main.go              start and flags
internal/extract/    reading rules: tasks, people, dates, transcripts
internal/app/        meetings, room, review, minutes, tasks, search, report, API
internal/agent/      adapters for a language model and a speech service
internal/platform/   accounts, workspaces, roles, billing, admin, translation
web/i18n/bn.json     Bangla dictionary, the English text is the key
web/templates/       pages
web/static/          styles, scripts, icon
```

## Tests

```sh
go test ./...
```

The tests cover due dates and weekday arithmetic in Bangla, English and mixed text, owners by nickname, guest access on every kind of page, private meetings, separate workspaces, simultaneous edits of one line, one task from a finding that is accepted several times at once, locked minutes, expiring links, series and carried tasks, the weekly report, reminders, calendar files, the API, answers of a model and of a speech service, and a complete Bangla dictionary.

## Known limits

- The rules read clear statements. Hints, irony and tasks spread over several lines need a person or a connected model.
- Speech recognition was tested against a stand-in service, not against a commercial one. Quality in Bangla depends on the service you connect.
- The API reference, audit log names, some labels in the administration area and the notes themselves are not translated. Minutes translate headings and dates, not the sentences.
- Browser dictation works only in browsers that offer speech recognition.
- The app stores no recordings after they are read, and it does not join online calls.
- One server process with one SQLite file. It is not built for several servers at once.

## License

[MIT](LICENSE)

## 🤝 Let's Connect & Collaborate

I am open to **Senior Remote Full-Stack Roles**, **AI Platform Architecture Contracts**, and **Enterprise Technical Advisory**.

- **Timezone:** UTC+6 (Dhaka / Rangpur, Bangladesh) — Flexible overlap with US, UK, and European business hours.
- **Delivery Mode:** Async-ready, Slack, Discord, Jira, GitHub, and production-first accountability.

| Channel | Address / Handle | Quick Action |
| --- | --- | --- |
| 🌐 **Primary Portfolio** | [imrandev.bd](https://imrandev.bd) | [Visit Site ↗](https://imrandev.bd) |
| 📝 **Contact Page** | [imrandev.bd/contact](https://imrandev.bd/contact) | [Start a Project ↗](https://imrandev.bd/contact) |
| 📦 **Packagist Packages** | [packagist.org/packages/imrandevbd/](https://packagist.org/packages/imrandevbd/) | [View Packages ↗](https://packagist.org/packages/imrandevbd/) |
| 💼 **LinkedIn Profile** | [linkedin.com/in/imranbru99](https://www.linkedin.com/in/imranbru99) | [Connect ↗](https://www.linkedin.com/in/imranbru99) |
| 🐙 **GitHub Profile** | [github.com/imranbru99](https://github.com/imranbru99) | [Follow ↗](https://github.com/imranbru99) |
| 💬 **WhatsApp Direct** | +880 1576-918420 | [Chat Now ↗](https://wa.me/8801576918420) |
| 📧 **Direct Email** | me@imrandev.bd | [Send Email ↗](mailto:me@imrandev.bd) |
| 🐦 **X (Twitter)** | [@imrandev_bd](https://x.com/imrandev_bd) | [Follow ↗](https://x.com/imrandev_bd) |
| 📺 **YouTube Tech** | [@ImranDevBD](https://www.youtube.com/@ImranDevBD) | [Subscribe ↗](https://www.youtube.com/@ImranDevBD) |

# Fir Project

Fir Project is a planned self-hosted, open-source project management tool.
Its project content is intended to be readable as Markdown files and backed up
with Git.

## Motivation and inspiration

Fir Project is inspired primarily by two projects:

- [LeafWiki](https://leafwiki.com/) ([source code](https://github.com/perber/leafwiki)):
  its free and open-source approach and Git-based backups.
- [Freedcamp](https://freedcamp.com/): its UI solutions, ease of use, and broad
  project-management feature set.

The goal is to combine the free, open-source, Git-backed foundation inspired by
LeafWiki with the approachable, feature-rich project-management experience
inspired by Freedcamp. Future development should selectively adapt ideas that
fit Fir Project, while keeping it self-hosted, secure, lightweight, and intuitive.

## Current status

Development is at an early stage. This repository currently contains a
local web preview, validator and JSON viewer for project hierarchies, task
dates, milestones, events and comments. The preview supports creating items,
light and dark themes, attachment uploads, item comment creation, title and
description editing, planning-field editing, a Gantt timeline, a month calendar, and an
interactive task board grouped by the status stored in each task. Board cards
can be dragged or moved with their status control, including nested subtasks.
Stale edits and board moves are rejected instead of overwriting newer versions.
Optional local accounts and OpenID Connect sign-in provide editor/viewer
project roles; see [account setup](docs/authentication.md).
Optional [Git backup](docs/git-backup.md) supports dedicated or shared repositories,
coalesced local commits, and automatic push to a configured remote.
Owner-local time tracking supports persistent start/stop timers and manual
records, with one active timer per user per project.
It does not yet provide calendar synchronization or Docker
deployment. Do not use it to manage production data yet.

## Planned features

- [ ] Remove Task List as a separate item type; keep tasks and recursively nested
  subtasks. Plan a safe migration for existing task-list content.
- [ ] Refine the UI toward state-of-the-art, intuitive UX with in-place editors,
  color-distinguished fields, and helpful icons, while retaining accessible labels.
- [ ] Organize workspaces around individual projects, each with its own Overview,
  Board, Gantt, and Calendar views.
- [ ] Allow creating new projects from the UI, not only through the CLI.
- [ ] Explore navigation alternatives to the sidebar tree and prefer a three-pane
  layout with clearly separated sections. The exact layout remains to be designed.
- [ ] Add discoverable settings menus for the relevant roles, including
  project-specific settings. Access must follow the user's permissions.
- [ ] Move post-installation application configuration into the UI, exposing all
  important settings to authorized roles rather than using CLI commands or
  manual configuration-file edits. This is a target, not the current behavior.
- [ ] Agree on the roles and personas, their responsibilities, and a permission
  matrix covering application and project settings before implementing them.

These are planned changes, not implemented behavior. Task lists and the current
navigation remain available until their replacements and migration are ready.

Other remaining work:

- Interactive Gantt scheduling and task dependencies.
- Account administration UI, password recovery, and network authentication hardening.
- Comment editing and deletion, and calendar integration.
- Browser-based backup configuration and recovery.
- Docker deployment.

## Run

Go 1.25 or newer is required.

```sh
go run ./cmd/firproject validate path/to/project
go run ./cmd/firproject show path/to/project
go run ./cmd/firproject serve path/to/project
go run ./cmd/firproject init path/to/new-project my-project "My project"
go test ./...
```

To try the web preview, run `go run ./cmd/firproject serve examples/website`
and open the URL shown in the terminal. Sign in with the temporary access code
printed there. The code changes on each start; keep it private. Stop the
preview with Ctrl+C.

You can also build a standalone executable with
`go build -o firproject ./cmd/firproject` and run
`./firproject serve examples/website` on Linux or macOS.
To start a new project instead of using the example, use the `init` command
above, then run `go run ./cmd/firproject serve path/to/new-project` (or use the
standalone executable if built).

The preview listens only on `127.0.0.1`, not the network. By default it uses a
single temporary shared access code. Individual accounts require an explicit
private authentication configuration; they do not enable network access.
It uses plain HTTP suitable only for this local preview: do not expose
or proxy it to a network. It reloads content on each page request. Item
edits detect stale versions, but cannot prevent a simultaneous external write
between the final check and publication. Do not edit project files externally
or run multiple preview servers on the same project while using the preview.
Attachments are stored with the project, limited to 10 MiB each, and served as
downloads without malware scanning. Git backup requires explicit setup; without
it, back up the project directory yourself. Treat downloaded files as untrusted.

Comments can be posted directly on their owning item. In this shared-access
preview, new comments use the `preview` author identifier, not a verified
individual identity. Account mode uses the signed-in user's stable ID instead.
Comment text is limited to 64 KiB of UTF-8 per comment
and displayed as escaped plain text; editing and deleting comments are not
implemented yet.

Use **Edit item** for a title or description and **Edit planning** for status,
priority, severity, and planned dates. Editing one does not change the other.
Markdown is shown as escaped plain text, not rendered HTML.
When an edit conflicts with another browser's save, the application retains your
draft and displays the latest saved fields alongside it. Merge the changes and
choose **Save reviewed changes**; if the item changed again, review repeats
instead of overwriting it. Real-time collaborative typing is not implemented.

The **Gantt** view shows work items in hierarchy order using only their planned
start and finish dates. Both dates are inclusive. A dot marks an item with only
one planned date; items with neither remain visible as unscheduled. Task
deadlines and event times do not set Gantt bars. The timeline is read-only;
open an item to edit its dates. Dependencies and drag-to-reschedule are not
implemented.

The **Calendar** view separates planned ranges, task deadlines, milestones, and
events with distinct labels and colors. Planned dates include both endpoints;
a single planned date appears only on that day. Event times are displayed in
UTC and their end is exclusive. Navigate months or use the month picker; theme
changes retain your selected month. The calendar is read-only and does not
synchronize with Google Calendar yet.

The **Time tracking** section on each item supports a running timer and manual
past-time entries. Timestamps are UTC. A timer survives sign-out and server
restarts; another timer cannot start for the same account in that project until
it stops. Only its author can stop it. In shared-code mode everyone uses the
same `preview` identity and therefore shares a single timer. Manual records may
overlap; they do not stop timers. Totals cover the selected item, not descendants,
and refresh when the page loads. Existing records cannot be edited or deleted
yet. Git snapshots include the time records.

See [the content format](docs/content-format.md) for the directory layout and
metadata. The format is experimental and may change before the first release.

## License

MIT; see [LICENSE](LICENSE).

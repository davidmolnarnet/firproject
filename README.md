# Fir Project

Fir Project is a planned self-hosted, open-source project management tool.
Its project content is intended to be readable as Markdown files and backed up
with Git.

## Current status

Development is at an early stage. This repository currently contains a
local web preview, validator and JSON viewer for project hierarchies, task
dates, milestones, events and comments. The preview supports creating items,
light and dark themes, attachment uploads, planning-field editing, and a
read-only task board grouped by the status stored in each task. The board
includes nested subtasks; status can be changed on the item, but cards cannot
be moved on the board. Editing titles and descriptions is not implemented.
It does not yet provide individual user accounts, project
permissions, Git backup, a calendar interface, a Gantt chart, or Docker
deployment. Do not use it to manage production data yet.

## Planned features

- Editable Kanban board with task status changes.
- Gantt chart for scheduling and visualizing task dates.
- Individual accounts and project permissions.
- Item comments, time tracking, calendar views, and calendar integration.
- Automatic Git backup and synchronization.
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

The preview listens only on `127.0.0.1`, not the network. Its single temporary
access code is not the planned multi-user authentication or permission
system. It uses plain HTTP suitable only for this local preview: do not expose
or proxy it to a network. It reloads content on each page request. Planning
edits detect stale versions, but cannot prevent a simultaneous external write
between the final check and publication. Do not edit project files externally
or run multiple preview servers on the same project while using the preview.
Attachments are stored with the project, limited to 10 MiB each, and served as
downloads without malware scanning. Automatic Git backup is not implemented;
back up the project directory yourself. Treat downloaded files as untrusted.

See [the content format](docs/content-format.md) for the directory layout and
metadata. The format is experimental and may change before the first release.

## License

MIT; see [LICENSE](LICENSE).

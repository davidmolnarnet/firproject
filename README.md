<p align="center">
  <img src="docs/images/fir-project.svg" width="72" height="72" alt="FirProject fir tree logo">
</p>

<h1 align="center">FirProject</h1>

<p align="center">
  <strong>Self-hosted project management. Human-readable files. Git backups.</strong>
</p>

<p align="center">
  <a href="#run">Quick start</a> &middot;
  <a href="#current-status">Features</a> &middot;
  <a href="#planned-features">Roadmap</a> &middot;
  <a href="#documentation">Documentation</a>
</p>

FirProject is a free, open-source project management tool for personal and
small-team projects. It combines a modern web UI with project content stored as
readable Markdown and YAML files, with optional Git-backed history and backups.

> **Early local preview, not production-ready.** The server binds only to
> `127.0.0.1`. Do not expose or proxy it to a network, even with individual
> accounts, and do not use it to manage production data yet.

## Preview

![FirProject task board in the light theme, with project navigation and tasks grouped by status](docs/images/preview-board.png)

*The current local preview, zoomed out to show the board and navigation, with
illustrative demo data. The interface is under active development; the screenshot
does not represent the planned UI redesign.*

## Table of contents

- [Preview](#preview)
- [Motivation and inspiration](#motivation-and-inspiration)
- [Why the name FirProject?](#why-the-name-firproject)
- [Current status](#current-status)
- [Planned features](#planned-features)
- [Run](#run)
  - [Start a new project](#start-a-new-project)
  - [CLI commands and the example project](#cli-commands-and-the-example-project)
- [Using the preview](#using-the-preview)
  - [Editing and conflicts](#editing-and-conflicts)
  - [Gantt and calendar](#gantt-and-calendar)
  - [Time tracking](#time-tracking)
- [Safety and limitations](#safety-and-limitations)
- [Documentation](#documentation)
- [License](#license)

## Motivation and inspiration

FirProject is inspired primarily by two projects:

- [LeafWiki](https://leafwiki.com/) ([source code](https://github.com/perber/leafwiki)):
  its free and open-source approach and Git-based backups.
- [Freedcamp](https://freedcamp.com/): its UI solutions, ease of use, and broad
  project-management feature set.

The goal is to combine the free, open-source, Git-backed foundation inspired by
LeafWiki with the approachable, feature-rich project-management experience
inspired by Freedcamp. Future development should selectively adapt ideas that
fit FirProject, while keeping it self-hosted, secure, lightweight, and intuitive.

## Why the name FirProject?

The name **fir** refers to the fir tree and its branching structure. Just as
branches divide into smaller branches, projects break down into smaller units
of work. Subtasks can have subtasks of their own, allowing the hierarchy to
grow as deep as your project needs.

## Current status

Development is at an early stage. This repository currently contains a
local web preview, a content validator, and a JSON viewer. Available today:

- **Structured projects:** epics, features, task lists, tasks, recursively nested
  subtasks, milestones, and events.
- **Planning and editing:** titles, descriptions, status, priority, severity,
  planned dates, and conflict-aware saves.
- **Multiple views:** an interactive Kanban board, a read-only Gantt timeline,
  and a monthly calendar.
- **Item-local collaboration:** comments and attachment uploads/downloads.
- **Time tracking:** persistent timers and manual records, with one active
  timer per user per project.
- **Appearance:** light, dark, and system themes.
- **Optional accounts:** local-password and OpenID Connect sign-in with
  editor/viewer project roles; see [account setup](docs/authentication.md).
- **Optional Git backup:** dedicated or shared backup repositories, coalesced
  local commits, and automatic push to a configured remote;
  see [Git backup](docs/git-backup.md).

Calendar synchronization, Docker deployment, and the redesigned workspace and
settings UI are not implemented yet. See the roadmap below.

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
- [ ] Establish a deployment pipeline.
- [ ] Create versioned releases.
- [ ] Generate release notes for every release.
- [ ] Add Docker deployment, including building container images and publishing
  them to Docker Hub.

These are planned changes, not implemented behavior. Task lists and the current
navigation remain available until their replacements and migration are ready.

Other remaining work:

- Interactive Gantt scheduling and task dependencies.
- Account administration UI, password recovery, and network authentication hardening.
- Comment editing and deletion, and calendar integration.
- Browser-based backup configuration and recovery.

## Run

Go 1.25 or newer is required to build or run from source. Run the following
commands from the repository root.

### Start a new project

Build the standalone executable and create a disposable local project:

```sh
go build -o firproject ./cmd/firproject
mkdir -p data
./firproject init data/my-project my-project "My project"
./firproject serve data/my-project
```

The project directory must not already exist when running `init`. On subsequent
starts, run only the `serve` command. The executable commands above are for
Linux and macOS; on Windows, build and run `firproject.exe`.

Open the **URL printed in the terminal** and sign in with the temporary access
code shown there. The code changes on each start; keep it private. Stop the
preview with Ctrl+C. The project files remain in `data/my-project`.

### CLI commands and the example project

The CLI can also be run directly through Go:

```sh
go run ./cmd/firproject init path/to/new-project my-project "My project"
go run ./cmd/firproject validate path/to/project
go run ./cmd/firproject show path/to/project
go run ./cmd/firproject serve path/to/project
go test ./...
```

To browse the included sample, run
`go run ./cmd/firproject serve examples/website`. Changes made in that preview
modify the tracked example files; use a separate project for experiments.

Serve flags must precede the project directory, for example
`./firproject serve --port 8080 data/my-project`. Without `--port`, the server
selects an available port.

## Using the preview

Use the **plus icons** beside items to add content. The sidebar provides
**Overview**, **Board**, **Gantt**, and **Calendar** views. Use the theme selector
to switch between light, dark, and system appearance.

### Editing and conflicts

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

### Gantt and calendar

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

### Time tracking

The **Time tracking** section on each item supports a running timer and manual
past-time entries. Timestamps are UTC. A timer survives sign-out and server
restarts; another timer cannot start for the same account in that project until
it stops. Only its author can stop it. In shared-code mode everyone uses the
same `preview` identity and therefore shares a single timer. Manual records may
overlap; they do not stop timers. Totals cover the selected item, not descendants,
and refresh when the page loads. Existing records cannot be edited or deleted
yet. Git snapshots include the time records.

## Safety and limitations

- **Local-only:** the preview uses plain HTTP on `127.0.0.1`. Never expose or
  proxy it to a network, even when individual accounts are enabled.
- **Authentication:** the default is a temporary shared access code. Individual
  accounts require an explicit private authentication configuration.
- **One server per project:** content reloads on each page request. Stale edits
  and board moves are rejected, but the final check and publication are not
  atomic against external writers. Do not edit project files externally or
  run multiple preview servers on the same project.
- **Untrusted attachments:** files are limited to 10 MiB each, served as
  downloads, and not malware-scanned. Treat downloaded files as untrusted.
- **Explicit backups:** Git backup requires setup. Without it, back up the
  project directory yourself.
- **Experimental format:** the on-disk format may change before the first
  release. Do not rely on the preview for production data.

Development follows a **security-first** principle, but the current software
remains risky and is not suitable for production. Report suspected security
issues privately to [info@firproject.com](mailto:info@firproject.com), following
the [security policy](SECURITY.md), rather than posting details publicly.

## Documentation

- [Content format](docs/content-format.md): directory layout, metadata, and
  interrupted-write recovery.
- [Authentication](docs/authentication.md): local accounts, OpenID Connect, and
  editor/viewer permissions.
- [Git backup](docs/git-backup.md): repository setup, remote push, and recovery.
- [Development guide](AGENTS.md): product decisions, remaining work, and
  verification guidelines.
- [Code of Conduct](CODE_OF_CONDUCT.md): community standards, based on the
  Contributor Covenant 2.1.
- [Security policy](SECURITY.md): development risks, supported versions, and
  private vulnerability reporting.

## License

MIT; see [LICENSE](LICENSE).

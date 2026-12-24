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
  <a href="#mvp-release-checklist">MVP</a> &middot;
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
- [Compatibility policy](#compatibility-policy)
- [MVP release checklist](#mvp-release-checklist)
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

- **Structured projects:** optional epics and features, tasks, recursively
  nested subtasks, milestones, and events.
- **Planning and editing:** titles, descriptions, status, priority, severity,
  planned dates, basic inline editors, and conflict-aware saves.
- **Multiple views:** an interactive Kanban board, a read-only Gantt timeline,
  and a monthly calendar.
- **Single-project workspace:** project navigation on the left, the selected
  view in the center, and item details on the right, stacked on narrow screens.
- **Item-local collaboration:** comments and attachment uploads/downloads.
- **Time tracking:** persistent timers and manual records, with one active
  timer per user per project.
- **Appearance:** light, dark, and system themes.
- **Optional accounts:** local-password and OpenID Connect sign-in with
  editor/viewer project roles; see [account setup](docs/authentication.md).
- **Optional Git backup:** dedicated or shared backup repositories, coalesced
  local commits, and automatic push to a configured remote;
  see [Git backup](docs/git-backup.md).

Calendar synchronization, Docker deployment, project selection and creation,
and the settings UI are not implemented yet. The preview workspace is not yet
the complete MVP workspace. See the roadmap below.

## Compatibility policy

The experimental preview may change incompatibly. The first MVP will be a fresh
installation; automatic migration of preview projects and accounts is not
planned. Preserve any preview data you need before resetting it; FirProject
will not silently delete it.

The preview no longer opens projects containing the old Task List layer.
Preserve the original project and backups before creating a new project; see
the [preview reset instructions](docs/content-format.md#resetting-older-preview-projects).

The first published MVP establishes the compatibility baseline. Later releases
will preserve published content, configuration, backup formats, and interfaces
without intentional breaking changes. Compatibility must not weaken security
or imply indefinite security maintenance of older releases.

## MVP release checklist

The first MVP targets **small-team HTTPS deployment behind a reverse proxy,
with a Docker installation path**. It retains local-password and OpenID Connect
authentication. Additional provider integrations, application-managed TOTP, and
security-key second factors follow after the MVP.

The initial system administrator will be created during installation through a
local web setup using a one-time code supplied in the terminal. This setup flow
is planned, not implemented.

The following capabilities and release safeguards are planned, not complete.
Existing preview features also require release-level verification. Until then,
the preview remains local-only and must not be exposed or proxied to a network.

- [ ] System and project administration with project-member permissions.
- [ ] Stable, compatible content, configuration, and backup formats.
- [ ] Projects, optional epics and features, tasks, and nested subtasks without
  a separate Task List layer.
- [ ] Single-server project ownership and reliable, recoverable writes.
- [ ] Project selection, creation, archiving, and recoverable deletion in an
  accessible three-pane workspace.
- [ ] Verified editing, planning, board, comments, attachments, and time tracking.
- [ ] Web-based local/OIDC account administration and recovery.
- [ ] Authorized application and project settings in the UI.
- [ ] Project Git backup and system backup/restore managed through the UI.
- [ ] Security audit and operational status.
- [ ] HTTPS and reverse-proxy support.
- [ ] Network security hardening and independent security review.
- [ ] Documented Docker deployment and recovery.
- [ ] Versioned releases, release notes, and published Docker images.
- [ ] Installation, permissions, recovery, and compatibility acceptance checks.

## Planned features

Beyond the MVP capabilities above, FirProject is planned to include:

- Richer in-place editing, additional conflict-aware fields, item history,
  reversible changes, and item trash.
- Expanded comment and attachment management, including optional Git LFS.
- Project-wide and cross-project search, quick navigation, My work, filters,
  and saved views.
- Following, mentions, notifications, and optional email digests.
- Templates, recurring tasks, and portable import/export.
- Additional authentication providers, TOTP, and security-key second factors.
- Interactive Gantt scheduling, task dependencies, and Google Calendar integration.
- Evaluation of discussions, plus a versioned API and webhooks.

These features are not implemented yet. See the [development guide](AGENTS.md)
for detailed development plans and decisions.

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
go run ./cmd/firproject inspect-recovery path/to/project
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

Use the **plus icons** beside items to add content. The left pane provides
**Overview**, **Board**, **Gantt**, and **Calendar** navigation. The center
shows the selected view; choose an item to see its details in the right pane.
The selection stays open when switching views. Status, priority, and severity
use both text and color. On narrow screens the panes stack vertically. Use the
theme selector to switch between light, dark, and system appearance.

### Editing and conflicts

Comments can be posted directly on their owning item. In this shared-access
preview, new comments use the `preview` author identifier, not a verified
individual identity. Account mode uses the signed-in user's stable ID instead.
Comment text is limited to 64 KiB of UTF-8 per comment
and displayed as escaped plain text; editing and deleting comments are not
implemented yet.

Use the inline editors in item details, or **Edit item** and **Edit planning**
for separate forms. Edit the title and description independently of status,
priority, severity, and planned dates; save other drafts before submitting.
Editing one section does not change the other.
Markdown is shown as escaped plain text, not rendered HTML.
When an edit conflicts with another browser's save, the application retains your
draft and displays the latest saved fields alongside it. Merge the changes and
choose **Save reviewed changes**; if the item changed again, review repeats
instead of overwriting it. Real-time collaborative typing is not implemented.
If an item is unavailable or a storage error occurs during an edit, the
returned form retains the submitted draft where possible. Copy it somewhere
safe before leaving the page; network interruptions cannot guarantee recovery.
Creation forms also retain submitted drafts after reported storage errors.
Check whether the item was created before retrying to avoid duplicates.
Comment and manual-time drafts can be copied from a recovery page if the
project cannot be displayed. Check for an existing record before retrying.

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
- **One server per project:** preview servers coordinate using an exclusive
  project lock. A crash can leave an orphaned lock requiring inspection; see
  [lock recovery](docs/content-format.md#preview-server-lock).
  The project directory itself must not be a symbolic link. Ambiguous paths
  involving symbolic links and `..` are rejected; use an unambiguous path.
  The lock does not coordinate older binaries, external writers, or distributed
  hosts. Do not edit project files externally or run other servers on the same
  project. Stale edits and board moves are rejected, but the final check and
  publication are not atomic against external writers.
- **Untrusted attachments:** files are limited to 10 MiB each, served as
  downloads, and not malware-scanned. Treat downloaded files as untrusted.
- **Explicit backups:** Git backup requires setup. Without it, back up the
  project directory yourself. Interrupted or ambiguous backup data stops
  automatic snapshots and displays a recovery warning until safely resolved; see
  [Git backup recovery](docs/git-backup.md#failure-recovery).
  Detected replacement backup stages and source-registry stages are preserved
  for inspection; failed backup-stage cleanup also reports that recovery is
  required. A replaced or unreleasable backup lock similarly requires review.
  Concurrent projects sharing a repository retry when its backup lock is busy.
  A possibly published write also queues a backup, which proceeds only if the
  project validates; the write still requires inspection.
  Backup and account configuration paths use their actual filesystem locations.
  Copied snapshot files and, on Unix, staged directories are synced before
  publication, but full crash safety is not guaranteed. Restore to a new
  project directory and validate its content; a separate repository is
  recommended for resumed backups. See
  [restore instructions](docs/git-backup.md#restore). Slow storage can delay
  the final backup during shutdown.
- **Interrupted writes:** staging entries and locks may require manual
  inspection. A detected replacement of a staged entry is rejected and left
  for inspection. Failed project initialization also leaves replaced or
  nonempty directories for inspection. If cleanup fails, the preview reports
  a save error rather than treating it as an ordinary validation or conflict
  response. When a running preview detects an uncertain write, it pauses further
  project writes and displays recovery guidance without exposing filesystem
  paths. On shutdown it retains the project lock, blocking another preview
  until the lock is removed. Inspect the project and lock first. Preserve any
  staged data and follow the
  [recovery instructions](docs/content-format.md#interrupted-write-recovery)
  before removing anything. On Unix, project initialization and content writes
  also sync affected directories; a sync failure after publication or cleanup
  requires inspection before retrying. Document read and close errors are
  reported. Process-exit recovery is tested, but complete crash safety is not
  guaranteed.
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
- [Deployment threat model](docs/deployment-threat-model.md): draft trust
  boundaries and security requirements for the first release.

## License

MIT; see [LICENSE](LICENSE).

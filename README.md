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

## Compatibility policy

The **first published MVP release** establishes the compatibility baseline.
Before that release, breaking changes are allowed, including removing Task List
and changing the experimental format. Document preview-format changes and any
required migration or reset steps; never silently discard existing data.

From the first release onward, **no intentional breaking changes** are allowed:

- Preserve backward and forward compatibility for published content,
  configuration, backup formats, and public interfaces as they are introduced.
  New releases must retain existing contracts; older readers must be able to
  retain newer data in the declared compatible representation, even when they
  cannot expose newer features.
- Prefer additive changes, explicit format versions, capability negotiation,
  and compatibility modes. Preserve unknown fields on read/write round trips;
  never silently drop unsupported data or require destructive conversion.
- Make compatibility a release gate: test baseline fixtures, old/new
  read/write combinations, backup/restore, upgrades, and rollback paths.
- Do not weaken security to preserve unsafe behavior. Resolve security and
  compatibility conflicts before release rather than silently breaking either.

This is a design and verification requirement, not a claim that arbitrary
future software can be guaranteed bug-free. Compatibility also does not imply
indefinite security maintenance of every historical binary.

## MVP release checklist

The first MVP targets **small-team HTTPS deployment behind a reverse proxy,
with a Docker installation path**. It retains local-password and OpenID Connect
authentication. Additional provider integrations, application-managed TOTP, and
security-key second factors follow after the MVP.

These are release gates, not claims about current readiness. Existing features
also need release-level verification. The current local-only restrictions stay
in force until the applicable security gates are completed and reviewed.

- [ ] Agree on the initial roles/personas and application/project permission
  matrix, including administration, recovery, and backup/restore privileges.
- [ ] Define and version the first-release content, configuration, and backup
  contracts; freeze baseline fixtures and test compatible evolution and rollback.
- [ ] Finalize the hierarchy without Task List, retain recursive subtasks, and
  document any required changes to existing preview projects.
- [ ] Enforce one authoritative server per project and crash-safe, coordinated
  writes, including interrupted-write and recovery tests.
- [ ] Ship a usable three-pane project workspace with project selection/creation,
  Overview, Board, read-only Gantt and Calendar, themes, and accessible navigation.
- [ ] Verify core editing and conflict handling, basic in-place editors,
  planning fields, board moves, owner-local comments and attachments, and
  persistent timer/manual time tracking end to end.
- [ ] Provide UI-based local/OIDC account administration, provisioning, password
  recovery, and server-enforced project permissions; keep shared-code access
  limited to local preview, never network deployment.
- [ ] Expose all important post-installation application and project settings
  through authorized UI menus, without requiring CLI or manual file edits.
- [ ] Provide UI-managed project Git backup and system backup/restore, with
  defined backup scope, protected private configuration, visible errors, and
  verified recovery; keep credentials out of project Git snapshots.
- [ ] Provide security audit events and an operational status view with visible
  backup/storage failures, health/readiness checks, and secret-free diagnostics.
- [ ] Implement and validate HTTPS/reverse-proxy and trusted-host handling,
  including proxy headers, secure cookies, OIDC redirects, and documented
  nginx, Caddy, and Traefik deployment examples.
- [ ] Harden network throttling and session lifecycles; independently review
  the deployment threat model and resolve release-blocking security findings.
- [ ] Deliver documented Docker deployment with persistent storage,
  least-privilege operation, credential rotation, and upgrade/recovery procedures.
- [ ] Establish a verified deployment/release pipeline, versioned releases,
  generated release notes, and Docker image publication to Docker Hub.
- [ ] Pass clean-install, multi-user permission, restart, backup/restore, and
  compatibility acceptance checks before approving the first deployable release.

Post-MVP work includes advanced field/comment/attachment management, optional
attachment Git LFS support, item
history and trash, search and My work, saved views, notifications, templates,
recurring tasks, import/export, additional authentication providers and second
factors, interactive Gantt/dependencies, Google Calendar integration,
discussion evaluation, and public API/webhook integrations. Preserve the MVP
contracts as these features are added.

## Planned features

The full roadmap starts with first-release foundations and delivery, then
builds additional capabilities on the MVP. The MVP checklist above defines the
minimum release scope; security-first and compatibility apply to every item.

- [ ] Agree on roles and personas, their responsibilities, and the permission
  matrix for application-wide and project-specific actions and settings.
- [ ] Establish the first-release compatibility baseline for content,
  configuration, backups, and published interfaces; disallow intentional
  breaking changes after that release.
- [ ] Define the deployment threat model and obtain an independent review to
  guide authentication, trust boundaries, and network protections.
- [ ] Remove Task List as a separate item type before the first release; keep
  tasks and recursively nested subtasks, documenting preview migration steps.
- [ ] Enforce a single authoritative server per project. External editing while
  serving remains unsupported.
- [ ] Make writes crash-safe and coordinated, including multi-file operations,
  interrupted-write recovery, and explicit disk-full/error handling.
- [ ] Version content formats and migrations, preserve unknown fields, and test
  backward/forward compatibility, upgrades, backup/restore, and rollback.
- [ ] Design a clear three-pane layout and explore navigation alternatives to
  the sidebar tree before implementing the redesigned workspace.
- [ ] Organize workspaces around individual projects, each with its own Overview,
  Board, Gantt, and Calendar views.
- [ ] Allow creating new projects from the UI, with role-based authorization
  and safe filesystem isolation.
- [ ] Add discoverable, role-aware application and project settings menus,
  enforcing the agreed permissions on the server as well as in the UI.
- [ ] Add operator-friendly account provisioning, administration, and password
  recovery through the UI.
- [ ] Add browser-based project Git backup configuration, administration, and
  recovery without weakening repository isolation or credential handling.
- [ ] Add UI-based system backup and restore, distinct from project Git backups,
  with role-based authorization and safeguards against accidental data loss.
- [ ] Move all important post-installation application configuration into the
  authorized UI instead of CLI commands or manual configuration-file edits.
- [ ] Refine the UI toward state-of-the-art, intuitive UX with in-place editors,
  color-distinguished fields, helpful icons, and accessible labels.
- [ ] Add a security audit log for authentication events, permission changes,
  exports, and restore operations, with access controls and no logged secrets.
- [ ] Implement and validate deliberate TLS/reverse-proxy and trusted-host
  configuration to support running behind proxies such as nginx, Caddy, or
  Traefik before enabling network access. This is planned, not current support.
- [ ] Harden network-facing throttling and review authentication, operations,
  and session lifecycles before enabling network access.
- [ ] Add an operational status view, visible backup/storage failures,
  health/readiness endpoints, and structured diagnostics without secrets.
- [ ] Complete real-infrastructure deployment, backup/restore, and
  credential-rotation guidance, validate recovery, and finish production
  hardening before production use.
- [ ] Build Docker container images and document Docker deployment.
- [ ] Establish a deployment pipeline.
- [ ] Generate release notes for every release.
- [ ] Create versioned releases.
- [ ] Publish release Docker images to Docker Hub.
- [ ] Extend conflict-aware editing to other existing fields, including
  participants, task deadlines, and event timestamps.
- [ ] Add per-item change history, reversible edits, and a trash/restore workflow
  for accidental deletion without requiring a full system restore.
- [ ] Add comment editing and deletion on each owning item, and complete
  attachment management with appropriate security controls.
- [ ] Add optional Git LFS handling for attachment payloads where supported by
  the backup remote; preserve normal Git operation when LFS is not enabled,
  verify object upload/download and full backup/restore, and report missing
  tooling or objects explicitly.
- [ ] Add a rebuildable local search index while keeping human-readable project
  files as the authoritative source of data.
- [ ] Add permission-aware global search across projects, tasks, and comments,
  plus keyboard-driven quick navigation such as Ctrl+K.
- [ ] Add a cross-project My work view for assigned, upcoming, overdue, and
  currently timed tasks.
- [ ] Add consistent filters and saved views across the relevant project views.
- [ ] Add item following, mentions, an in-app notification inbox, and optional
  email digests with user-controlled notification preferences.
- [ ] Add reusable project and task templates.
- [ ] Add recurring tasks for routine work and maintenance.
- [ ] Add import and portable CSV/JSON export, documenting field mappings and
  unsupported data before transfer; never silently lose content.
- [ ] Broaden authentication provider support after discussing and agreeing on
  provider types, protocols, requirements, and priorities. Do not select or
  implement additional integrations before that discussion.
- [ ] Add user-managed TOTP and security-key (WebAuthn/FIDO2) second factors
  through the UI, with secure enrollment, revocation/replacement, and account
  recovery for lost authenticators.
- [ ] Add interactive Gantt scheduling and task dependencies, preserving nested
  subtasks and keeping planned dates separate from deadlines and event times.
- [ ] Add a Google Calendar connector.
- [ ] Evaluate discussions without separating item comments from their owners.
- [ ] Add a versioned public API and webhooks with scoped permissions and safe
  outbound-request controls, including protection against internal-network access.

These are planned changes, not implemented behavior. Task lists and the current
navigation remain available until their first-release replacements are ready.
Releases and container images must retain the experimental, local-only, and
non-production warnings while those limitations remain.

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

# FirProject development guide

## Product and decisions

- FirProject is a free, open-source, self-hosted project management tool.
  Aim for a secure, lightweight application with a fast, modern web UI.
- The official product name is **FirProject**, with this exact casing and no
  space. Preserve existing technical identifiers, commands, and file paths.
- Security-first is a mandatory design and development principle. Evaluate
  security implications before implementation, prefer safe defaults and least
  privilege, and never weaken protections for feature speed or convenience.
  This does not imply production readiness; preserve the development-risk
  warnings and follow [the security policy](SECURITY.md) for private reporting.
- The two primary inspirations are [LeafWiki](https://leafwiki.com/)
  ([source](https://github.com/perber/leafwiki)) for its free and open-source
  approach and Git backups, and [Freedcamp](https://freedcamp.com/) for its UI
  solutions, ease of use, and broad feature set. Combine these strengths by
  selectively adapting suitable ideas, without sacrificing security,
  lightweight operation, or intuitive UX.
- Source code, comments, documentation, and the product UI are in English.
- Use a hierarchy rather than relying on labels: Project, optional Epic,
  optional Feature, Task, and recursively nested subtasks. Removing the existing
  Task List layer is planned, not implemented; preserve existing content until
  a safe migration is available. Projects also have milestones and events.
  Items can have multiple participants.
- Target project-scoped workspaces, each with Overview, Board, Gantt, and Calendar
  views, and allow creating projects from the UI. These changes remain planned.
- Prefer a three-pane layout and intuitive in-place editing, color-distinguished
  fields, and helpful icons with accessible labels. Sidebar navigation need not
  mirror the content tree; the replacement layout remains to be designed.
- Plan discoverable, role-aware settings menus, including project settings.
  After installation, application configuration must be managed through the UI
  rather than CLI commands or manual configuration-file edits. Expose all
  important settings only to authorized roles and enforce permissions on the
  server, not just through menu visibility. This remains a future target;
  current CLI and private configuration-file setup are still required.
- Agree on roles, personas, responsibilities, and the application/project
  permission matrix before implementing the settings model. The current
  editor/viewer roles do not settle the future role design.
- Comments and attachments belong to their owning item. Project content should
  remain human-readable, text-based, and organized as files and directories.
  See [the content format](docs/content-format.md).
- Planning fields apply to projects, epics, features, lists, tasks, milestones,
  and events, not comments or attachments. Status, priority, severity, and
  planned start and finish are optional. Planned dates are separate from task
  deadlines and event timestamps. Preserve existing custom statuses and
  compatibility with existing content.
- Git backup and remote push are core features: automatic local
  commits with short coalescing and automatic remote push when configured.
  Never accidentally initialize, commit, or push the application's source
  repository as a project backup.
- Both per-project and shared backup repositories are supported. Each project
  has one authoritative application server, with multiple browser users. Git is
  a backup destination, not an external editing interface; do not pull remote
  history into live content or force-push divergent histories.
- Support direct and Docker deployment eventually. Keep user-facing text
  English and preserve the light, dark, and system theme options.

## Current implementation

- Go 1.25 or newer. `cmd/firproject` provides `init`, `validate`, `show`, and
  `serve`, plus `generate-password` and `backup-init`.
  `internal/content` handles the on-disk format and validation;
  `internal/preview` implements the local web preview and embedded assets.
- The preview can browse and create items, edit titles, descriptions, and
  planning fields, upload and download attachments, and show an interactive
  Kanban board, read-only Gantt timeline, and month calendar. Calendar entries
  distinguish planned ranges, deadlines, milestones, and UTC events.
  Comments can be created and
  displayed on their owner. Optional local-password and OpenID Connect accounts
  provide project-wide editor/viewer roles; the shared-code mode still uses
  `preview` as the comment author, not an individual identity.
  See [account setup](docs/authentication.md) and [README.md](README.md) for running it and
  current limitations.
- Time tracking is owner-local `time/<id>/entry.yaml`, with persistent timers
  and manual past-time records. Only one timer per actor per project may run;
  only its author can stop it. Shared-code sessions use the same `preview` actor.
  Totals cover only the selected item, not descendants. Backups include records.
- This is **not production-ready**. The preview always binds to loopback,
  even with individual accounts. Without `--auth-file` it uses one temporary
  shared access code. Never expose or proxy either mode to a network.
- Authentication configuration is private, outside project content, and bound
  to its canonical directory. Changes revoke all sessions. OIDC uses an
  explicitly configured HTTPS issuer and stable subject mappings, not email or
  profile-based automatic provisioning. Never store credentials in project Git.
- Item edits and Kanban moves reject stale revisions, but the final check and publication
  are not atomic against external writers. Do not edit the project externally
  or use multiple preview servers on the same project concurrently. Preserve
  Markdown bodies and unrelated metadata when editing.
- Text/planning conflicts display the latest values beside retained drafts for
  explicit reviewed resubmission; another concurrent save triggers review again.
- Optional `--backup-repo` snapshots validated projects into an explicitly
  initialized, separate repository. Saves coalesce on a two-second cadence;
  failures are shown and retried. Credentials stay outside project snapshots.
  See [Git backup operations](docs/git-backup.md) for restrictions and recovery.
- Attachment downloads are forced and limited to 10 MiB per file; they are not
  malware-scanned. Interrupted writes can leave staging entries; inspect them
  before removal as described in the content format documentation.

## Remaining work

- Remove Task List as a separate item type, retaining tasks and recursive
  subtasks. Design migration of existing lists without losing their content.
- Refine the UX with in-place editors, color-distinguished fields, and helpful
  icons. Explore alternatives to the sidebar tree, preferring three clear panes.
- Add project-scoped workspaces with Overview, Board, Gantt, and Calendar views,
  plus UI-based creation of new projects.
- Agree on roles and personas, their responsibilities, and permissions for
  application-wide and project-specific settings.
- Add role-aware settings menus, including project settings, and move all
  important post-installation application configuration into the authorized UI
  instead of CLI commands or manual configuration-file edits. Base access on the
  agreed permission matrix, with server-side authorization.
- Add operator-friendly account administration, password recovery and deliberate
  TLS/proxy configuration; harden and review authentication before network access.
- Extend editing to other existing fields and enforce a single authoritative
  server per project. External editing while serving remains unsupported.
- Add comment editing and deletion on each item, and complete attachment
  management with appropriate security controls.
- Add interactive Gantt scheduling and dependencies. Keep planned dates separate
  from deadlines and event times; preserve nested subtasks and existing task-list
  content until the planned migration is available.
- Add a Google Calendar connector; consider
  discussions without separating item comments from their owners.
- Add browser-based backup administration and recovery; extend operational
  validation without weakening repository isolation or credential handling.
- Establish a deployment pipeline.
- Create versioned releases.
- Generate release notes for every release.
- Add Docker deployment, including building container images and publishing
  them to Docker Hub.
- Add operational documentation and production hardening. Releases and container
  images must retain the experimental, local-only, and non-production warnings
  while those limitations remain.

## Development and verification

- Read existing code and tests before changes; keep changes focused and update
  related documentation. Preserve existing project data and surface errors.
- Include security considerations in design, implementation, and verification.
  Keep security reports and sensitive reproduction details out of public issues
  and contributions; use the reporting process in [SECURITY.md](SECURITY.md).
- Use standard Go tooling. Run targeted tests for a change; common checks are
  `go test ./...`, `go test -race ./...`, and `go vet ./...`.
- Keep the preview's host checks, sessions, CSRF protections, security headers,
  output escaping, and safe file handling intact. Treat external content and
  uploaded files as untrusted.
- Use isolated temporary projects when testing writes; do not modify or delete
  a user's project or credentials without explicit authorization.

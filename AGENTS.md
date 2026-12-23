# FirProject development guide

## Product and decisions

- FirProject is a free, open-source, self-hosted project management tool.
  Aim for a secure, lightweight application with a fast, modern web UI.
- The official product name is **FirProject**, with this exact casing and no
  space. Preserve existing technical identifiers, commands, and file paths.
- Design for backward and forward compatibility now. The first published MVP
  release establishes the baseline; intentional breaking changes are forbidden
  afterward. Before that release, breaking changes are allowed, but document
  preview migration/reset steps and never silently discard data. Follow
  [the compatibility policy](README.md#compatibility-policy), including additive
  versioned contracts, unknown-field preservation, compatibility modes, and
  cross-version upgrade/rollback and backup/restore release gates. Compatibility
  must not weaken security or imply security maintenance of every old binary.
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
  optional Feature, Task, and recursively nested subtasks. Remove the existing
  Task List layer before the first release, documenting preview migration
  requirements; this is planned, not implemented. Projects also have milestones
  and events. Items can have multiple participants.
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

## MVP release checklist

The first MVP targets small-team HTTPS deployment behind a reverse proxy, with
a Docker installation path. Retain the existing local-password and OpenID
Connect modes; additional provider integrations, application-managed TOTP, and
security-key second factors follow after the MVP.

Keep these release gates synchronized with
[the README MVP checklist](README.md#mvp-release-checklist). Existing features
also require release-level verification; unchecked gates do not mean every
underlying capability is missing. The current local-only restrictions remain
until the applicable security gates are completed and reviewed.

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

## Remaining work

Keep this checklist's scope and order synchronized with
[the README roadmap](README.md#planned-features). First-release foundations and
delivery come first, followed by capabilities built on the MVP. The MVP release
gates above define the minimum scope; security-first and compatibility apply
to every item.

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

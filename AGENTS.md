# FirProject development guide

## Documentation roles

- [README.md](README.md) is for users and interested readers: explain the
  product, current behavior, safe usage, limitations, and planned features at
  a high level. Keep its MVP checklist and roadmap aligned with the scope and
  order below, but do not put detailed development plans or open design
  decisions there.
- This file is the detailed development context: retain agreed decisions,
  unresolved questions, priorities, prerequisites, release gates, and
  implementation and verification requirements. Update it when those change.
- At every development stage, update both README.md and AGENTS.md to reflect
  the stage's results and remaining work, while preserving their distinct
  user-facing and development-context roles. Never imply unfinished work is
  complete.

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
  cross-version upgrade/rollback and backup/restore release gates. New releases
  must retain existing contracts; older readers must retain newer data in the
  declared compatible representation even if they cannot expose newer features.
  Test baseline fixtures and old/new read/write combinations before release.
  Compatibility must not weaken security or imply security maintenance of every
  old binary; resolve security and compatibility conflicts before release.
- Security-first is a mandatory design and development principle. Evaluate
  security implications before implementation, prefer safe defaults and least
  privilege, and never weaken protections for feature speed or convenience.
  This does not imply production readiness; preserve the development-risk
  warnings and follow [the security policy](SECURITY.md) for private reporting.
- Use [the deployment threat model](docs/deployment-threat-model.md) as a draft
  security-design input. Independent review and the MVP security gates remain
  required before network access; the draft does not authorize deployment.
- The two primary inspirations are [LeafWiki](https://leafwiki.com/)
  ([source](https://github.com/perber/leafwiki)) for its free and open-source
  approach and Git backups, and [Freedcamp](https://freedcamp.com/) for its UI
  solutions, ease of use, and broad feature set. Combine these strengths by
  selectively adapting suitable ideas, without sacrificing security,
  lightweight operation, or intuitive UX.
- Source code, comments, documentation, and the product UI are in English.
- Use a hierarchy rather than relying on labels: Project, optional Epic,
  optional Feature, Task, and recursively nested subtasks. The preview no
  longer creates or opens Task Lists; preserve legacy projects and follow the
  documented preview reset instructions. Projects also have milestones and
  events. Items can have multiple participants.
- Target project-scoped workspaces, each with Overview, Board, Gantt, and Calendar
  views, and allow creating projects from the UI. Project selection and
  creation remain planned.
- Prefer a three-pane layout and intuitive in-place editing, color-distinguished
  fields, and helpful icons with accessible labels. The agreed layout places
  project navigation on the left, the selected view in the center, and item
  details on the right; further workspace refinement remains planned.
- Plan discoverable, role-aware settings menus, including project settings.
  After installation, application configuration must be managed through the UI
  rather than CLI commands or manual configuration-file edits. Expose all
  important settings only to authorized roles and enforce permissions on the
  server, not just through menu visibility. This remains a future target;
  current CLI and private configuration-file setup are still required.
- During installation, create the initial system administrator through local
  web setup using a one-time code supplied in the terminal. This is planned,
  not implemented.
- The agreed initial MVP roles are system administrator, project administrator,
  and project member with editing access. There is no read-only MVP role.
  Project administrators can add and remove existing accounts as project
  members. Only system administrators create, disable, and recover application
  accounts and assign or revoke system-administrator roles; at least one active
  system administrator must remain. System administrators and the relevant
  project administrators can assign and revoke project-administrator roles.
  System administrators have no automatic application access to projects but
  can assign themselves;
  permission changes must be auditable. This is not a confidentiality boundary
  against a system administrator who can grant their own access. Any active
  account can create a project and becomes its initial project administrator.
  Assign a replacement active project administrator before removing, revoking,
  or disabling the last one; account disabling must enforce this across every
  affected project. System administrators and the relevant project
  administrators can manage project Git backups; only system administrators
  can manage full-system backup/restore. System backups may include project
  content and separately protected private configuration. Members can read,
  create, and edit project items, comment, upload attachments, and track their
  own time. Project administrators manage general project settings and can
  archive and delete projects. Archived projects remain readable but cannot be
  changed until restored by a project administrator. Deleted projects first go
  to recoverable trash; permanent deletion separately requires the project name
  and confirmation. They remain in trash until a project administrator restores
  or permanently deletes them. Preserve existing project Git and system backups
  and warn that they can retain deleted content. System administrators can view
  system and project audit events; project administrators can view only their
  own projects' events. Agree on operational recovery details before implementing
  these workflows.
  Users may change their own local password with their current password;
  recovery remains system-administrator-only. The first MVP is a fresh install,
  with no required preview-data or role migration. Document reset steps and
  warn operators to preserve needed preview data; never silently delete it.
  Agree on remaining responsibilities and the application/project permission
  matrix before implementing the settings model. The current editor/viewer
  roles remain unchanged for now.
- Comments and attachments belong to their owning item. Project content should
  remain human-readable, text-based, and organized as files and directories.
  See [the content format](docs/content-format.md).
- Planning fields apply to projects, epics, features, tasks, milestones,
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

- Go 1.25 or newer. `cmd/firproject` provides `init`, `validate`, `show`,
  `inspect-recovery`, and `serve`, plus `generate-password` and `backup-init`.
  `internal/content` handles the on-disk format and validation;
  `internal/preview` implements the local web preview and embedded assets.
- The preview can browse and create items, edit titles, descriptions, and
  planning fields, upload and download attachments, and show an interactive
  Kanban board, read-only Gantt timeline, and month calendar. Calendar entries
  distinguish planned ranges, deadlines, milestones, and UTC events.
  Its initial single-project workspace uses the agreed three-pane layout and
  stacks panes on narrow screens. Basic title/description and planning editors
  are available inline or in separate forms; conflicts open the existing
  reviewed-resubmission form.
  Comments can be created and
  displayed on their owner. Optional local-password and OpenID Connect accounts
  provide project-wide editor/viewer roles; the shared-code mode still uses
  `preview` as the comment author, not an individual identity.
  See [account setup](docs/authentication.md) and [README.md](README.md) for running it and
  current limitations.
- Projects and epics can contain features; projects, epics, features, and tasks
  can contain tasks, with recursive subtasks. The preview rejects legacy `lists`
  directories without modifying them. There is no automatic conversion; see
  [preview reset](docs/content-format.md#resetting-older-preview-projects).
  Existing legacy backup snapshots require the older format to inspect; create
  a separate backup repository for a reset project. Release-level hierarchy
  and recovery acceptance verification remains required.
- Time tracking is owner-local `time/<id>/entry.yaml`, with persistent timers
  and manual past-time records. Only one timer per actor per project may run;
  only its author can stop it. Shared-code sessions use the same `preview` actor.
  Totals cover only the selected item, not descendants. Notes round-trip exactly
  through creation and timer stop; previously lost text cannot be recovered
  automatically. Backups include records.
- This is **not production-ready**. The preview always binds to loopback,
  even with individual accounts. Without `--auth-file` it uses one temporary
  shared access code. Never expose or proxy either mode to a network.
- Authentication configuration is private, outside project content, and bound
  to its canonical directory. Changes revoke all sessions. OIDC uses an
  explicitly configured HTTPS issuer and stable subject mappings, not email or
  profile-based automatic provisioning. Authentication paths resolve symlinks
  before `..` normalization, including on account reload; the final file must
  not be a symlink and its resolved location is checked against the project.
  Never store credentials in project Git.
- Item edits and Kanban moves reject stale revisions, but the final check and publication
  are not atomic against external writers. Do not edit the project externally
  or use older servers concurrently. Current preview servers use a per-project
  lock; project validation and lock acquisition reject a symbolic-link project
  root even with trailing separators or `.` components. Project validation,
  locking, and recovery inspection reject paths whose filesystem target differs
  from the cleaned path; `serve` checks the original path before converting it
  to an absolute path. This avoids targeting a different project through a
  symlink followed by `..`. An orphaned lock requires inspection, and
  distributed locking is not supported. See
  [lock recovery](docs/content-format.md#preview-server-lock).
  Preserve Markdown bodies and unrelated metadata when editing.
  When a write requires recovery, the preview pauses further mutations; CLI
  shutdown retains the lock and returns an error. On Unix, staged content writes
  and relevant directory operations are synced, but crash safety and atomicity
  across multiple files are not guaranteed. Other platforms do not implement
  this directory syncing.
- Text/planning conflicts display the latest values beside retained drafts for
  explicit reviewed resubmission; another concurrent save triggers review again.
  Their authenticated POST forms also retain submitted drafts when the item
  cannot be read, is missing, or the save fails. Errors remain visible and
  logged where appropriate, and retry retains the original revision for
  conflict checking. Network or browser failure can still lose unsaved drafts.
- Item creation also retains submitted fields when the project cannot be read,
  the parent is unavailable, the type is invalid for that parent, or a storage
  error occurs. A failed response can have an ambiguous outcome; the UI warns
  users to check for duplicates before retrying. Comment and manual-time drafts
  are shown on a copy-only recovery page when their save fails or the project
  cannot be displayed; users must check for existing records before retrying.
- Optional `--backup-repo` snapshots validated projects into an explicitly
  initialized, separate repository. Saves coalesce on a two-second cadence;
  failures are shown and retried. Credentials stay outside project snapshots.
  Backup paths resolve symlinks before normalization so initialization cannot
  target an existing directory merely because lexical cleaning changed the path;
  source projects are validated before canonicalization.
  Copied snapshot files are synced before publication; read, write, sync, and
  close failures stop the snapshot. Copying checks cancellation between reads,
  but filesystem calls including sync cannot be interrupted by a context.
  On Unix, staged snapshot directories are also synced child-first.
  Publication and source-registry directory entries and Git's own persistence
  remain outside this guarantee; directory sync is not implemented on non-Unix.
  Snapshot creation refuses pre-existing backup staging or source-registry
  staging entries and reports them for manual inspection before binding a
  source or changing history. The preview distinguishes these entries and
  invalid or ambiguous pending snapshots with operator recovery guidance,
  without displaying private paths or raw errors. Recovery remains manual and
  full crash durability is not guaranteed. A recovery warning remains visible
  across failed retries until a snapshot succeeds.
  Backup staging directories and retained previous snapshots are checked
  against their recorded identity before publication, restoration, and
  cleanup; detected replacements are preserved and reported as requiring
  manual recovery. These checks are not atomic against external manipulation.
  When releasing the backup lock, the server checks that its directory was not
  replaced and reports a failure rather than removing a replacement. Neither
  this check nor the project lock makes concurrent external lock manipulation
  safe.
  See [Git backup operations](docs/git-backup.md) for restrictions and recovery.
- Attachment downloads are forced and limited to 10 MiB per file; they are not
  malware-scanned. Interrupted writes can leave staging entries; inspect them
  before removal as described in the content format documentation. Staged
  item directories and document files are checked against their recorded
  identity before publication and cleanup; a detected replacement is reported
  and preserved. These checks are not atomic and do not support external writers
  or fully crash-safe directory operations.

## MVP release checklist

The first MVP targets small-team HTTPS deployment behind a reverse proxy, with
a Docker installation path. Retain the existing local-password and OpenID
Connect modes; additional provider integrations, application-managed TOTP, and
security-key second factors follow after the MVP.

Keep the scope and order of these release gates synchronized with the
high-level [README MVP checklist](README.md#mvp-release-checklist); detailed
decisions and implementation gates belong here. Existing features
also require release-level verification; unchecked gates do not mean every
underlying capability is missing. The current local-only restrictions remain
until the applicable security gates are completed and reviewed.

Checked subitems record completed decisions or preview capabilities, not
approval of their parent release gate. Automated tests are not a substitute for
the outstanding release-level acceptance and independent security review.

- [ ] Agree on the initial roles/personas and application/project permission
  matrix, including administration, recovery, and backup/restore privileges.
  - [x] Record the agreed initial system administrator, project administrator,
    and editing project member roles, together with the decisions above on
    administration, project membership, and backup privileges.
  - [ ] Agree on remaining personas, responsibilities, recovery details, and
    the complete action-by-action application/project permission matrix.
- [ ] Define and version the first-release content, configuration, and backup
  contracts; freeze baseline fixtures and test compatible evolution and rollback.
  - [x] Document the post-release compatibility policy and preview reset policy.
  - [ ] Define versioned contracts, baseline fixtures, unknown-field handling,
    compatibility modes, and upgrade, rollback, and restore tests. The current
    experimental validator rejects unknown metadata; it is not the baseline.
- [ ] Finalize the hierarchy without Task List, retain recursive subtasks, and
  document any required changes to existing preview projects.
  - [x] Implement the preview hierarchy with optional epics and features,
    direct tasks, and recursively nested subtasks without Task List.
  - [x] Reject legacy Task Lists without modifying them, document preservation
    and [preview reset](docs/content-format.md#resetting-older-preview-projects),
    and add [hierarchy](internal/content/create_test.go) and
    [legacy-rejection](internal/content/validate_test.go) regression tests.
  - [ ] Complete release-level hierarchy, reset, and recovery acceptance checks.
- [ ] Enforce one authoritative server per project and crash-safe, coordinated
  writes, including interrupted-write and recovery tests.
  - [x] Add a local per-project preview lock held through request draining and
    final backup, with [interprocess exclusion and recovery tests](cmd/firproject/main_test.go).
  - [x] Detect interrupted content stages; pause preview writes and retain the
    lock when a write requires recovery, with path-free guidance and retained
    supported drafts.
  - [x] Sync staged content files and, on Unix, affected directories; report
    uncertain publication and cleanup failures for inspection.
  - [ ] Complete coordinated multi-file writes, crash-safe recovery, disk-full
    and power-loss testing, and single-authority enforcement for every
    supported deployment. External writers and distributed locking remain
    unsupported.
- [ ] Ship a usable three-pane project workspace with project selection,
  creation, archiving, recoverable deletion, Overview, Board, read-only Gantt
  and Calendar, themes, and accessible navigation.
  - [x] Provide the initial responsive single-project three-pane preview with
    Overview, Board, Gantt, Calendar, and light/dark/system themes.
  - [ ] Implement project selection, creation, archive/restore, recoverable
    deletion, and confirmed permanent deletion with the agreed permissions.
  - [ ] Complete workspace navigation, accessibility, and release acceptance
    verification.
- [ ] Verify core editing and conflict handling, basic in-place editors,
  planning fields, board moves, owner-local comments and attachments, and
  persistent timer/manual time tracking end to end.
  - [x] Implement these core capabilities in the local preview, including
    basic inline text/planning editors and conflict-aware text, planning, and
    board updates.
  - [x] Add targeted content and HTTP regression tests for these capabilities,
    including [inline editing](internal/preview/edit-text_test.go),
    [timer ownership](internal/content/time_test.go), and
    [stale board moves](internal/preview/board_test.go).
  - [ ] Complete browser-based, multi-user, failure/recovery, and accessibility
    acceptance checks across the complete workflows.
- [ ] Provide UI-based local/OIDC account administration, provisioning, password
  recovery, and server-enforced project permissions; keep shared-code access
  limited to local preview, never network deployment.
  - [x] Provide local-password and OIDC sign-in with editor/viewer roles in the
    loopback-only preview.
  - [ ] Implement first-install administrator setup, account administration and
    recovery, and the agreed MVP roles and server-side permissions.
- [ ] Expose all important post-installation application and project settings
  through authorized UI menus, without requiring CLI or manual file edits.
- [ ] Provide UI-managed project Git backup and system backup/restore, with
  defined backup scope, protected private configuration, visible errors, and
  verified recovery; keep credentials out of project Git snapshots.
  - [x] Provide optional preview Git snapshots, coalesced local commits, remote
    push, dedicated/shared repositories, and visible backup errors.
  - [x] Test isolated snapshot restore and continued work, shared-repository
    contention/retry, and preservation of both projects in remote history; see
    [backup tests](internal/backup/git_test.go).
  - [ ] Agree on remaining system-backup/recovery scope and deliver authorized
    UI management, protected configuration, and release-level recovery checks.
- [ ] Provide security audit events and an operational status view with visible
  backup/storage failures, health/readiness checks, and secret-free diagnostics.
  - [x] Display preview Git backup status and path-free recovery warnings.
  - [ ] Implement the audit log, broader operational status, storage failures,
    health/readiness checks, and secret-free diagnostics.
- [ ] Implement and validate HTTPS/reverse-proxy and trusted-host handling,
  including proxy headers, secure cookies, OIDC redirects, and documented
  nginx, Caddy, and Traefik deployment examples.
- [ ] Harden network throttling and session lifecycles; independently review
  the deployment threat model and resolve release-blocking security findings.
  - [x] Write the [draft deployment threat model](docs/deployment-threat-model.md).
  - [ ] Obtain independent review and complete network-facing hardening and
    release-blocking security remediation before enabling network access.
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

Keep this checklist's scope and order reflected in the high-level
[README roadmap](README.md#planned-features). The MVP release gates above
define the minimum scope; security-first and compatibility apply to every
item. Prioritize the first ten MVP release gates by importance and prerequisites,
including decisions that need user input:

- [ ] **1. Permissions and foundations:** agree on the remaining permission matrix;
   protect single-server ownership through shutdown; strengthen write and
   directory durability and safe interrupted-write recovery; verify
   backup/restore and existing features.
- [ ] **2. First-release data model:** verify the Task List removal and documented
   preview reset, then define and validate the first-release compatibility baseline.
- [ ] **3. Further decisions:** agree on remaining recovery and backup/restore scope
   before implementing features that depend on them.
- [ ] **4. MVP implementation and security:** build the project workspace, account
   and settings UI, backups, audit/operations capabilities, and reviewed network
   security on those foundations. Complete security gates before network access.
- [ ] **5. MVP delivery:** validate Docker deployment, recovery, compatibility, and
   release automation; complete acceptance checks before publishing.
- [ ] **6. Post-MVP:** build the remaining advanced features and integrations on the
   compatible first-release contracts.

- [ ] Agree on roles and personas, their responsibilities, and the permission
  matrix for application-wide and project-specific actions and settings.
  - [x] Document the agreed initial roles and the concrete permissions and
    safeguards already listed under Product and decisions.
  - [ ] Agree on the remaining responsibilities and complete permission matrix.
- [ ] Establish the first-release compatibility baseline for content,
  configuration, backups, and published interfaces; disallow intentional
  breaking changes after that release.
  - [x] Document the intended compatibility and preview reset policies.
  - [ ] Define and test the versioned contracts and cross-version baseline.
- [ ] Version content formats and migrations, preserve unknown fields, and test
  backward/forward compatibility, upgrades, backup/restore, and rollback.
  - [ ] Define and implement a compatible unknown-field representation to
    replace experimental rejection, and verify old/new read/write behavior.
- [ ] Complete release-level verification of the Task List removal and preview
  reset, including tasks and recursively nested subtasks.
  - [x] Remove Task List from the preview hierarchy, reject legacy data without
    modification, document reset steps, and cover the hierarchy with tests.
  - [ ] Complete release-level verification and recovery acceptance.
- [ ] Enforce a single authoritative server per project. External editing while
  serving remains unsupported.
  - [x] Coordinate current preview processes with a per-project lock through
    shutdown and final backup; test interprocess exclusion and orphan recovery.
  - [ ] Address all supported deployment and crash-recovery cases before release;
    distributed locking and concurrent external writers are not supported.
- [ ] Make writes crash-safe and coordinated, including multi-file operations,
  interrupted-write recovery, and explicit disk-full/error handling.
  - [x] Add staged-write inspection, uncertain-write suspension and lock
    retention, file sync, and Unix directory sync with failure tests.
  - [ ] Complete multi-file coordination, durable publication on supported
    platforms, disk-full/power-loss testing, and safe recovery procedures.
- [ ] Refine and validate the three-pane workspace and its navigation beyond
  the initial single-project preview.
  - [x] Provide the initial responsive single-project three-pane layout.
- [ ] Organize workspaces around individual projects, each with its own Overview,
  Board, Gantt, and Calendar views.
  - [x] Provide these views for the current single-project preview.
- [ ] Allow creating new projects from the UI, with role-based authorization
  and safe filesystem isolation.
- [ ] Allow project administrators to archive and restore projects, move them to
  recoverable trash until manually restored or deleted, and permanently delete
  them with confirmation; retain existing backups and agree on operational
  recovery details.
- [ ] Complete release-level end-to-end verification of editing, planning,
  board moves, comments, attachments, and persistent/manual time tracking.
  - [x] Implement the preview workflows and targeted automated tests, including
    basic inline editors and conflict handling.
  - [ ] Verify complete browser, multi-user, accessibility, storage-error, and
    restart/recovery scenarios before release.
- [ ] Add operator-friendly account provisioning, administration, and password
  recovery through the UI.
  - [x] Support local-password and OIDC accounts configured privately for the
    current loopback preview.
  - [ ] Implement first-install setup, account administration and recovery in
    the UI, with the agreed server-enforced roles.
- [ ] Add discoverable, role-aware application and project settings menus,
  enforcing the agreed permissions on the server as well as in the UI.
- [ ] Move all important post-installation application configuration into the
  authorized UI instead of CLI commands or manual configuration-file edits.
- [ ] Add browser-based project Git backup configuration, administration, and
  recovery without weakening repository isolation or credential handling.
  - [x] Provide configured preview Git backups with local commits, optional
    remote push, visible errors, and isolated restore/continued-work tests.
- [ ] Add UI-based system backup and restore, distinct from project Git backups,
  with role-based authorization and safeguards against accidental data loss.
- [ ] Refine the UI toward state-of-the-art, intuitive UX with in-place editors,
  color-distinguished fields, helpful icons, and accessible labels.
  - [x] Provide basic inline title/description and planning editors in preview.
  - [ ] Complete the broader UX, accessibility, and in-place editing work.
- [ ] Add a security audit log for authentication events, permission changes,
  exports, and restore operations, with access controls and no logged secrets.
- [ ] Add an operational status view, visible backup/storage failures,
  health/readiness endpoints, and structured diagnostics without secrets.
  - [x] Show preview Git backup status and recovery warnings.
  - [ ] Implement the complete operational view, storage failures,
    health/readiness endpoints, and secret-free diagnostics.
- [ ] Implement and validate deliberate TLS/reverse-proxy and trusted-host
  configuration to support running behind proxies such as nginx, Caddy, or
  Traefik before enabling network access. This is planned, not current support.
- [ ] Define the deployment threat model and obtain an independent review to
  guide authentication, trust boundaries, and network protections.
  - [x] Document the draft threat model.
  - [ ] Obtain independent review and resolve release-blocking findings.
- [ ] Harden network-facing throttling and review authentication, operations,
  and session lifecycles before enabling network access.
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

Unchecked items are not complete; checked subitems describe existing preview
capabilities or agreed decisions, not release approval. The current single-project
navigation remains available until its first-release replacement is ready.
Releases and container images must retain the experimental, local-only, and
non-production warnings while those limitations remain.

## Development and verification

- Shared-backup tests cover overlapping project snapshots, lock contention,
  retry, and preservation of both projects in remote history.
- A separate-process test covers live lock exclusion and orphaned lock/staging
  recovery after unclean exit; it is not a power-loss durability test.
- A created backup lock that cannot be inspected or released, or is replaced,
  requires recovery; ordinary contention on an existing lock remains retryable.
  A failed retry must not erase a preceding recovery warning; success clears it.
- Failed project initialization syncs the parent after removing its own empty
  directory; a failed cleanup sync requires recovery even if it is not visible.
- A failed backup-stage removal is an interrupted-backup recovery error: the
  stage can be partially removed and the UI must immediately signal review.
- On Unix, removing a failed content-write stage also syncs its parent.
  If that sync fails, require recovery even when the stage is no longer visible;
  its removal may not survive a crash.
- On Unix, backup snapshot staging syncs copied files and staged directories
  child-first before publication. Publication directory entries and Git
  storage still lack a complete crash-durability guarantee; staged directory
  sync is not implemented on non-Unix systems.

- Read existing code and tests before changes; keep changes focused and update
  related documentation. Preserve existing project data and surface errors.
- Failed project initialization only removes an empty directory when its
  identity still matches the recorded directory. Identity checks are not atomic;
  concurrent filesystem changes remain unsupported.
- Backup source-registry staging files are checked for replacement before
  publication and cleanup; detected replacements require manual recovery.
- Backup restore regression tests cover continued edits and timer use in an
  isolated restored project, old-source binding rejection, and a fresh backup.
- Content write cleanup failures retain both causes and require recovery;
  preview handlers must prioritize that condition over ordinary user errors.
- Interrupted content writes show path-free recovery guidance in the preview;
  supported edit, creation, comment, and manual-time drafts remain available.
- A recovery-required write pauses further preview project mutations for that
  server process; reads remain available. CLI shutdown retains the project
  lock and returns failure; restart requires manual lock removal, which must
  follow inspection.
- Project lock directory creation and removal are synced on Unix. A failed
  creation sync leaves the lock for inspection; filesystem and non-Unix
  limitations still prevent a complete crash-safety guarantee.
- On Unix, staged content creation and document replacement sync affected
  directories; a post-publication sync failure is an uncertain save requiring
  inspection. Project initialization also syncs its directory and actual parent;
  other platforms do not provide this directory-sync implementation.
- Content document reads report both read and close failures, including when a
  document exceeds its size limit.
- Preview mutations with uncertain write outcomes request a Git backup; project
  validation still blocks snapshots while interrupted-write stages remain.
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

# Fir Project development guide

## Product and decisions

- Fir Project is a free, open-source, self-hosted project management tool.
  Aim for a secure, lightweight application with a fast, modern web UI.
- Source code, comments, documentation, and the product UI are in English.
- Use a hierarchy rather than relying on labels: Project, optional Epic,
  optional Feature, Task List, Task, and recursively nested subtasks. Projects
  also have milestones and events. Items can have multiple participants.
- Comments and attachments belong to their owning item. Project content should
  remain human-readable, text-based, and organized as files and directories.
  See [the content format](docs/content-format.md).
- Planning fields apply to projects, epics, features, lists, tasks, milestones,
  and events, not comments or attachments. Status, priority, severity, and
  planned start and finish are optional. Planned dates are separate from task
  deadlines and event timestamps. Preserve existing custom statuses and
  compatibility with existing content.
- Git backup and synchronization are core planned features: automatic local
  commits with short coalescing and automatic remote push when configured.
  Never accidentally initialize, commit, or push the application's source
  repository as a project backup.
- Support direct and Docker deployment eventually. Keep user-facing text
  English and preserve the light, dark, and system theme options.

## Current implementation

- Go 1.25 or newer. `cmd/firproject` provides `init`, `validate`, `show`, and
  `serve`. `internal/content` handles the on-disk format and validation;
  `internal/preview` implements the local web preview and embedded assets.
- The preview can browse and create items, edit planning fields, upload and
  download attachments, and show a read-only Kanban board. Existing comments
  are displayed on their owner. See [README.md](README.md) for running it and
  current limitations.
- This is **not production-ready**. The preview binds to loopback and uses one
  temporary shared access code. It is not individual authentication or
  authorization; never expose or proxy it to a network.
- Planning edits reject stale revisions, but the final check and publication
  are not atomic against external writers. Do not edit the project externally
  or use multiple preview servers on the same project concurrently. Preserve
  Markdown bodies and unrelated metadata when editing.
- Attachment downloads are forced and limited to 10 MiB per file; they are not
  malware-scanned. Interrupted writes can leave staging entries; inspect them
  before removal as described in the content format documentation.

## Remaining work

- Design and implement secure individual accounts, authentication, and
  project-level roles and permissions before enabling network access.
- Provide safe editing of titles, descriptions, and other existing fields,
  including robust conflict handling and coordination with external editors.
- Add comment creation and management on each item, and complete attachment
  management with appropriate security controls.
- Make the Kanban board interactive and add a Gantt chart based on planned
  dates. Preserve task lists and nested subtasks in the UX.
- Add time tracking, calendar views, and a Google Calendar connector; consider
  discussions without separating item comments from their owners.
- Implement the approved Git backup and synchronization behavior safely,
  including failure reporting, recovery, and remote credential handling.
- Add Docker deployment, operational documentation, and production hardening.

## Development and verification

- Read existing code and tests before changes; keep changes focused and update
  related documentation. Preserve existing project data and surface errors.
- Use standard Go tooling. Run targeted tests for a change; common checks are
  `go test ./...`, `go test -race ./...`, and `go vet ./...`.
- Keep the preview's host checks, sessions, CSRF protections, security headers,
  output escaping, and safe file handling intact. Treat external content and
  uploaded files as untrusted.
- Use isolated temporary projects when testing writes; do not modify or delete
  a user's project or credentials without explicit authorization.

# Experimental content format

The format may change incompatibly before the first published MVP release.
This document describes the current implementation. Projects containing the
former Task List layer are not opened or changed by the current preview; see
the [reset instructions](#resetting-older-preview-projects).

The first release establishes the compatibility baseline. Subsequent format
evolution must preserve backward and forward compatibility, unknown data on
round trips, and compatible upgrade/rollback and backup/restore paths. Versioned
formats and migration behavior must follow
[the compatibility policy](../README.md#compatibility-policy); these safeguards
are planned requirements, not a claim that the current experimental format
already implements them.

Staged content files, attachment payloads, and document replacements are synced
before publication; a file write, sync, or close error prevents their publication.
Document validation also reports read and close failures instead of accepting an
incomplete or uncertain read.
On Unix systems, item, comment, attachment, and time-record creation also syncs
the staging directory and affected parent directories. Document replacements
sync their parent directory before and after publication. Initial project
creation syncs the project and its actual parent directory after writing the
project document, but creates the project directory in place rather than
publishing it as a staged unit. A directory sync failure after publication is
reported as requiring inspection: the change may already be visible and must
not be blindly retried. Directory sync failures are reported rather than
silently ignored; filesystems that do not support it cannot use these writes.
This directory-sync implementation is not available on non-Unix systems.
These measures improve data durability but are not a complete crash-safety
guarantee: other operations are not fully synced, multi-file operations are not
fully coordinated, and external writers remain unsupported.
If project initialization fails, cleanup removes only an empty directory whose
identity still matches the recorded directory. Replaced or nonempty entries
are left for inspection. Identity checks are not atomic and do not make
concurrent filesystem changes safe.

Each project is a directory containing `project.md`. Its identifier does not
depend on the project directory name. Other objects live in directories named
after their identifiers:

```text
project-directory/
  project.md
  epics/
    website/
      epic.md
      features/
        publishing/
          feature.md
          tasks/
            write-guide/
              task.md
              tasks/
                first-draft/
                  task.md
```

Only projects may contain `epics`. Projects and epics may contain `features`;
projects, epics, features, and tasks may contain `tasks`. A task in a task
directory is a subtask of that directory's task. Nesting is subject to
operating-system filesystem path and directory limits.

Project directories may also contain `milestones/<id>/milestone.md` and
`events/<id>/event.md`. Projects, epics, features, tasks, milestones,
and events can each contain `comments/<id>/comment.md`.
They can also contain `attachments/<id>/attachment.md` and an accompanying
binary `attachments/<id>/data`. Attachment metadata has `type: attachment`,
an `id`, and `title` containing the original filename. Binary files are limited
to 10 MiB each. Attachment data is included in configured
[Git backups](git-backup.md), along with its metadata and owner-local comments.

Each object has a Markdown document with YAML front matter:

```markdown
---
type: task
id: write-guide
title: Write the guide
status: open
priority: high
severity: moderate
planned_start: 2026-03-01
planned_finish: 2026-03-12
assignees:
  - alice
start: 2026-03-01
due: 2026-03-15
---

Describe the work here.
```

`type`, `id`, and `title` are required, except that comments do not require a
title. The types are `project`, `epic`, `feature`, `task`, `milestone`,
`event`, `comment`, and `attachment`; the directory and filename determine
the expected type. Except for projects, `id` must match the directory name.
Identifiers contain lowercase ASCII letters, digits and hyphens, start with a
letter or digit, and are at most 64 characters. Identifiers must be unique
throughout a project, including across object types. A title must contain
non-whitespace text. `status` and `assignees` are optional; assignee values are
identifiers, not names. The current validator does not resolve them to accounts
or define workflow states.

Projects, epics, features, tasks, milestones, and events can have
optional `status`, `priority`, `severity`, `planned_start`, and
`planned_finish` fields. Planning dates use `YYYY-MM-DD`; the finish cannot
precede the start. These dates are independent of deadlines and event times.
Priority values are `low`, `medium`, `high`, and `urgent`; severity values
are `minor`, `moderate`, `major`, and `critical`. Empty or missing fields
mean not set. The preview offers `open`, `in-progress`, and `done` statuses,
and preserves existing custom statuses.
Comments and attachments do not have these planning fields.

## Resetting older preview projects

The former `lists/<id>/list.md` layer is no longer supported. Validation and
the server reject a project containing a legacy `lists` directory without
deleting or converting it. There is no automatic project or backup migration.

1. Stop every server using the project and its backup repository. Preserve an
   untouched copy of the complete old project and its Git backups. Preserve
   private authentication configuration separately and protect its credentials.
2. Create a new project in a **new** directory with `firproject init`. Recreate
   any needed hierarchy and content there after reviewing the old project.
   The former list can have its own description, planning fields, comments,
   attachments, and time records as well as nested tasks. Keep the original:
   some historical metadata and records cannot be recreated through the current
   UI, and this process is not a lossless automatic conversion.
3. Validate the new project. If using accounts, configure the private account
   file for the new canonical project path. If using Git backup, initialize a
   **new** dedicated backup repository; retain the old repository and history.

Old snapshots containing Task Lists also cannot be restored directly into the
current preview. To inspect them, keep an appropriate older preview executable
and use a separate copy of the data, with all servers stopped beforehand.
Older previews are experimental and loopback-only; do not expose or proxy them
to a network. Do not remove the preserved data or backups until you have
independently verified everything you need.

## Time tracking

Work items (not comments or attachments) may contain
`time/<id>/entry.yaml`. These records are owner-local data, not separate work
items and not part of the task hierarchy. Their IDs are unique project-wide.
For example:

```yaml
id: time-example
author: alice
created: 2026-03-01T12:00:00Z
started: 2026-03-01T10:00:00Z
finished: 2026-03-01T11:30:00Z
source: manual
notes: Wrote the project guide
```

`id`, `author`, `created`, `started`, and `source` are required. Timestamps use
RFC 3339 with an explicit timezone; the application writes UTC with fractional
seconds when needed. `source` is `manual` or `timer`. Manual records require
`finished`; for a timer its absence means still running. A finish must be later
than the start. At most one unfinished timer per author is allowed throughout
one project. Notes are optional UTF-8 of at most 1000 bytes. Unknown keys,
duplicate IDs, symlinks, extra files, and multiple YAML documents are rejected.
New time entries and stopped timers preserve note text, including line endings and
leading blank lines. Older preview versions could lose leading blank lines
when writing notes; inspect earlier backups if recovery is needed.

The application rejects manual records in the future, but allows overlapping
manual records. Start/stop times are server-generated; the signed-in identity
supplies authorship. Shared-code preview sessions all use `preview`. Timers are
persisted state, not in-memory stopwatches; they survive server restarts and
sign-out. Account disablement does not erase historical records or
automatically stop a running timer. Only the same author with an editor role
can stop it; operators must consider active timers before revoking that role.
Duration summaries are derived, not stored, and cover only their owning item.
The initial UI does not edit or delete completed records.

Time entries are included in Git snapshots. Tracking time does not rewrite
the owner's Markdown. Timer stop uses the same revision-checked staged file
replacement as item edits. An interrupted timer creation may leave a
`.fir-time-*` staged directory under `time`; an interrupted stop may leave a
`.fir-edit-*` file in the timer directory. Stop the server and inspect an orphan
before targeted cleanup.

## Other dates and metadata

Tasks may also have legacy `start` and `due` dates in `YYYY-MM-DD` form; a due
date must not be earlier than the legacy start date. Milestones require a `due` date
in the same form. These are calendar dates without a time or timezone. For
now, milestones belong directly to a project and are not linked to tasks.

Events require `start` and `end` timestamps in RFC 3339 form with an explicit
timezone offset, such as `2028-03-01T10:00:00+01:00`. The end must be later
than the start. All-day events are not yet supported.

Comments require an `author` user identifier, a `created` RFC 3339 timestamp
with timezone, and a non-empty Markdown body. User identifiers are not yet
checked against accounts. Comments cannot themselves contain comments.
The preview creates comments inside their owner's `comments/<id>` directory,
with a server-generated UTC creation timestamp. In shared-code mode its author
is `preview`; with individual accounts it is the authenticated user's stable ID.
New comment bodies must be non-empty UTF-8 text of at most 64 KiB.
This shared author does not identify an authenticated individual.

Metadata not defined here is rejected so typos and unsupported content do not
silently pass validation. Markdown content is not interpreted by the
validator. Files are limited to 1 MiB. Symbolic links and unexpected files or
directories within the project are rejected; the empty preview server lock
described below is reserved operational state, not project content. The Git repository itself should
be outside an individual project directory. Documents must be UTF-8; both LF
and CRLF line endings are accepted. Markdown body bytes, including line
endings and leading blank lines, are preserved when reading.

The format is experimental. The preview can create items and comments, update
titles, descriptions, and planning fields, and upload attachments, but editing
comments is not implemented yet. Optional Git snapshots use a separate dedicated
repository, not a `.git` directory inside live content. Project access
permissions and authentication credentials live outside project content; see
[account setup](authentication.md). Historical author/assignee identifiers remain
valid even when an account is no longer configured.
Text edits, planning updates, and Kanban status changes reject stale revisions.
Planning updates preserve the Markdown body byte-for-byte; text edits replace
only the title and body. Both check other metadata before publishing, and leave
comments and attachments untouched. The YAML front matter may be reformatted.
These revision checks do not coordinate with external writers; do not edit
project files externally while using the preview, since a concurrent write can
occur between the final check and publication.

## Interrupted write recovery

An interrupted upload, item, comment, or time-record creation can leave a
`.fir-upload-...`, `.fir-create-...`, `.fir-comment-...`, or `.fir-time-...`
staging directory under its parent. An interrupted text, planning, status, or
timer update can leave a `.fir-edit-...` file. If validation reports one, stop
the preview and inspect the orphaned entry and its published counterpart
before acting. A staged entry may contain otherwise unpublished data; preserve
it separately until you have determined whether it must be recovered. Do not
blindly delete staging entries. Validation reports possible interrupted-write
stages explicitly and refuses to load the project; Git backup also refuses to
snapshot the invalid source. The preview displays a recovery warning without
exposing filesystem paths and retains supported form drafts. Recovery is manual,
not automatic.
Before publishing or cleaning up a staged item directory or document file,
the preview checks whether its identity still matches the one recorded during
creation.
If a replacement is detected, it reports an error and leaves that entry for
inspection. This check is not atomic with the subsequent filesystem operation;
it does not make concurrent external changes safe or provide crash safety.
If cleanup itself fails, the server logs both the original write failure and
the cleanup failure. The preview reports a server error rather than presenting
the original failure as an ordinary conflict or validation error.
On Unix, the parent directory is synced after removing a failed write's staging
entry. If that sync fails, the removal may not survive a crash; the server
requires recovery even if the entry is no longer visible.
The same applies when cleanup removes an empty directory after failed project
initialization; an uncertain removal requires inspection before retrying.
When a write requires recovery, the running preview pauses further project
mutations, shows a read-only warning, and retains supported drafts. On shutdown
the CLI leaves the server lock in place and exits with an error so another
preview cannot start without operator action. Stop the server and inspect the
affected item, any staged data, and the lock before starting it again.

For a read-only list of possible staging entries and the project lock, run:

```sh
firproject inspect-recovery /path/to/project
```

Paths in the output are quoted and relative to the project directory. The
command also works when the project fails validation, does not follow symlinks
found within the project, and does not inspect stage contents or decide whether
a lock is stale. An
active server may have an in-progress stage, so stop and verify all servers
before taking recovery action. A successful inspection is not validation and
does not guarantee that all damage was found; run `firproject validate` after
review and recovery. Keep the output private because paths can reveal project
information.

## Preview server lock

Each current `serve` process exclusively creates an empty `.fir-server-lock`
directory at the project root and holds it until HTTP shutdown and any final
backup finish. On Unix, its parent directory is synced when the lock is created
and removed; sync failures are reported. This does not guarantee durability on
every filesystem, and directory syncing is not implemented on non-Unix systems.
The project root itself must be a directory, not a symbolic
link, including when a path has trailing separators or `.` components.
Validation, locking, and recovery inspection reject a project path if
filesystem resolution differs from its cleaned form, as can happen with a
symbolic-link parent followed by `..`. Use an unambiguous project path instead.
If graceful HTTP shutdown times out, the server closes
connections but still waits for in-flight request handlers to finish before
the final backup and unlock. A stuck handler can therefore delay shutdown;
forcibly terminating the process can leave an orphaned lock. A second current
server cannot start on the same project, including through a symlinked parent
path. The lock is not project content and
is excluded from Git snapshots; a non-empty or symbolic-link lock is invalid.
On shutdown, the server refuses to remove a lock directory whose identity no
longer matches the one it created, or if a write required recovery; it reports
the failure for inspection. The empty lock does not record why it was retained;
consult the server output.

The lock coordinates cooperating current preview processes only. It does not
protect against external editors, older binaries, removal or replacement of
the lock while serving, or distributed deployments. Do not run servers on
different hosts against the same project.

An unclean shutdown can leave an orphaned lock and prevent startup. Stop and
verify that **all** processes and hosts that could use the project have stopped;
inspect the exact `.fir-server-lock` directory, affected content, and any staging
entries before acting. Only after inspection, if the lock is confirmed orphaned
and empty, remove that exact directory with `rmdir`, then restart. Never remove
a non-empty lock or force a lock removal while any server might be active.
Automated tests cover an unclean process exit with an orphaned lock and staged
data, followed by inspection and recovery. They do not simulate power loss.

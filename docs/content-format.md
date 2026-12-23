# Experimental content format

The format may change incompatibly before the first published MVP release,
including removal of the Task List layer shown below. This document describes
the current implementation, not that future format. Document preview migration
or reset steps before making such changes; never silently discard data.

The first release establishes the compatibility baseline. Subsequent format
evolution must preserve backward and forward compatibility, unknown data on
round trips, and compatible upgrade/rollback and backup/restore paths. Versioned
formats and migration behavior must follow
[the compatibility policy](../README.md#compatibility-policy); these safeguards
are planned requirements, not a claim that the current experimental format
already implements them.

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
          lists/
            launch/
              list.md
              tasks/
                write-guide/
                  task.md
                  tasks/
                    first-draft/
                      task.md
```

Project, epic, and feature directories may each have a `lists` directory.
Only projects may contain `epics`, only epics may contain `features`, and
only lists and tasks may contain `tasks`. A task in a task directory is a
subtask of that directory's task and inherits the enclosing list. Nesting is
subject to operating-system filesystem path and directory limits.

Project directories may also contain `milestones/<id>/milestone.md` and
`events/<id>/event.md`. Projects, epics, features, lists, tasks, milestones,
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
title. The types are `project`, `epic`, `feature`, `list`, `task`, `milestone`,
`event`, `comment`, and `attachment`; the directory and filename determine
the expected type. Except for projects, `id` must match the directory name.
Identifiers contain lowercase ASCII letters, digits and hyphens, start with a
letter or digit, and are at most 64 characters. Identifiers must be unique
throughout a project, including across object types. A title must contain
non-whitespace text. `status` and `assignees` are optional; assignee values are
identifiers, not names. The current validator does not resolve them to accounts
or define workflow states.

Projects, epics, features, lists, tasks, milestones, and events can have
optional `status`, `priority`, `severity`, `planned_start`, and
`planned_finish` fields. Planning dates use `YYYY-MM-DD`; the finish cannot
precede the start. These dates are independent of deadlines and event times.
Priority values are `low`, `medium`, `high`, and `urgent`; severity values
are `minor`, `moderate`, `major`, and `critical`. Empty or missing fields
mean not set. The preview offers `open`, `in-progress`, and `done` statuses,
and preserves existing custom statuses. Existing files need no migration.
Comments and attachments do not have these planning fields.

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
directories within the project are rejected. The Git repository itself should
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
This is not a cross-process lock: do not run multiple previews on one project
or edit its files externally while using the preview, since a concurrent write
can occur between the final check and publication.
An interrupted upload, item creation, or comment creation can leave a
`.fir-upload-...`, `.fir-create-...`, or `.fir-comment-...` staging directory
under its parent; an interrupted planning
update can leave a `.fir-edit-...` file. If validation reports one, stop the
preview and inspect it before removing an orphaned staging entry.

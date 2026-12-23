# Automatic Git backups

Git is an optional **backup destination**, not a second editing interface.
Each project has one authoritative FirProject server, with multiple browser
users. Concurrent browser edits are resolved in the application before their
saved result is backed up. Collaborative live typing is not implemented.

The original project directory stays where it is. FirProject copies validated
snapshots to a dedicated Git working directory, coalesces saves into local
commits, and pushes to `origin` when configured. It never pulls, merges remote
files into the live project, force-pushes, or adopts an existing repository.

## Setup

Install Git with HTTPS support; SSH remotes also require OpenSSH. Commands below
use a built `firproject` executable.

Choose a **new**, dedicated directory outside the live project, authentication
directory, and application source repository:

```sh
firproject backup-init /private/backups/fir-projects
firproject serve --backup-repo /private/backups/fir-projects /data/my-project
```

The parent directory must exist. `backup-init` refuses any existing destination
instead of initializing it, including an existing source-code repository.
Initialization errors may leave the newly created directory for inspection.
Serving without `--backup-repo` never initializes or writes a Git repository.
Keep all service options before the project path.

The backup layout is:

```text
fir-projects/
  .git/                     # local repository metadata and private source registry
  fir-backup.json            # dedicated-backup marker
  projects/
    my-project/
      project.md
      lists/
      comments/
      attachments/
```

Comments, time records, and attachment bytes are included, as are all other validated content
files. Account configuration, password hashes, OIDC credentials, and sessions
are **not** project content and must stay outside both the source project and
the backup directory. Git history retains previous versions and removed
attachments; deletion in a later version is not a secure purge from history.

### Separate or shared repositories

For a separate repository per project, initialize a separate backup directory
for each and pass the corresponding path to its server.

For multiple projects in one repository, give each project a unique stable ID
and pass the **same** backup directory to their servers. Each snapshot updates
only `projects/<that-project-id>`. A local source registry in
`.git/fir-sources.json` binds each ID to its canonical source directory; another
directory with the same ID is rejected rather than overwriting it. Do not copy
that registry into Git history or edit it while servers are running.

Repository operations are serialized with a local lock. A busy repository can
temporarily show a backup warning on another server; it retries automatically.
This lock is not a distributed lock: do not mount a shared repository across
hosts or run two authoritative servers for the same project.

## Timing and status

On startup the server queues an initial snapshot. Successful item creation,
text/planning edits, Kanban moves, comments, uploads, and time tracking queue another snapshot.
Saves are grouped on a two-second cadence, without indefinitely postponing
backup during a continuous editing burst. Unchanged snapshots create no
additional commit. The source read lock is held only while validating and
copying; remote networking does not block application edits.

The project UI shows pending, successful, or failed backup status, including
the last completed success time in UTC. Reload to refresh this status. A remote
failure is still a failure even if its local commit succeeded. Failed backups
retry after approximately 30 seconds; existing local commits are pushed on a
later retry even if no new files changed.

Normal Ctrl+C/SIGTERM shutdown drains HTTP requests, stops the worker, then
attempts a final backup with a ten-second total deadline. Individual Git
commands are bounded to 30 seconds during normal operation and cannot request
interactive credentials. Abrupt termination or shutdown timeouts may leave
changes saved only in the live project until the next successful snapshot.
Do not treat the status banner or a local Git repository on the same disk as a
substitute for independent off-machine backups.

## Remote push

Use an empty remote repository you control, or one containing this backup's
existing `main` history. Configure it explicitly:

```sh
git -C /private/backups/fir-projects remote add origin git@git.example:team/fir-backups.git
```

Only a single remote named `origin` and a single push destination are supported.
SSH and HTTPS URLs are accepted, as are absolute local paths to bare
repositories. Embedded URL passwords, HTTPS userinfo, query-string credentials,
unencrypted HTTP, and executable Git transports are rejected.
HTTPS certificates must be trusted, and automatic HTTP redirects are disabled;
configure the final canonical repository URL.

For SSH, provision a dedicated least-privilege key through a properly protected
SSH agent or service account. Provision and verify host keys out of band;
unknown/changed host keys are rejected, not automatically trusted. SSH runs in
batch mode. Do not put keys in project directories, images, Git content, or
command-line arguments.

For HTTPS, configure a trusted noninteractive credential helper specifically
for the backup repository using your platform's private credential store.
FirProject ignores ambient `GIT_*` variables and system/global Git
configuration to prevent operations from being redirected into another
repository. Therefore, a helper configured only in global Git configuration
is not inherited. Avoid helpers that store tokens as plaintext or contain a
secret in the helper command itself. Credential helpers are trusted executable
configuration and must be operator-controlled.

Git hooks, signing prompts, fsmonitor commands, global attributes, and source
attributes are not used; the backup repository must not contain Git attributes
or unrelated files. Local repository configuration and `.git` metadata are
trusted operator state, not untrusted imported project content.

No automatic pull or merge runs. Under the single-authoritative-server model,
the remote is not another editable source. If something modifies its history,
push fails visibly without changing the source project or overwriting remote
commits. Stop affected servers and investigate both histories; do not solve the
warning with a force push. Reconcile or choose a new dedicated backup
destination deliberately. Resolving unexpected remote divergence and modifying
remote credentials are currently operator tasks, not browser functions.

## Planned attachment Git LFS support

Optional Git LFS handling for attachment payloads is planned after the MVP,
where the backup remote supports it. It is not currently implemented.
Non-LFS backups must remain available, and live project attachments must remain
ordinary files. An LFS backup must verify the actual objects are uploaded and
retrievable for a complete restore; committing pointer files alone is not
sufficient. Missing tooling or objects must produce explicit errors.

The current restrictions on Git attributes, filters, and hooks remain in
effect until an explicit, reviewed LFS integration is implemented.

## Failure recovery

- Check the UI and server output. Git subprocess output is deliberately
  suppressed because providers/helpers can print secrets. Logs identify the
  failing Git operation without recording remote credentials or responses.
- Correct connectivity, permissions, credential-helper or SSH configuration;
  pending local commits will retry automatically.
- If an interrupted operation leaves `.git/fir-backup.lock`, first stop every
  server using that repository and confirm no Git process is active. Inspect
  it before removing **only that named orphan lock directory**. Git can also
  leave its own index lock; inspect rather than blindly deleting it.
- Temporary `.git/fir-stage-*`, `.git/fir-stage-*-previous`, and
  `.git/fir-sources-*` entries are private staging/recovery artifacts, not
  committed content. Stop writers and inspect them before targeted cleanup.
- Unrelated staged paths cause an error rather than being included in a
  project's automatic commit. Do not edit or stage files manually in a running
  backup working directory.

## Restore

Stop the live project server before restoring. Clone a remote backup into a new
private directory, or inspect a local backup's history. Select the intended
commit, then copy `projects/<id>` into a **new** live project directory. Keep an
untouched copy of the original project until you have validated the restore:

```sh
firproject validate /data/restored-project
```

Account credentials are intentionally separate: restore/provision them
independently, and update the private authentication configuration's canonical
project path. Do not start a second server against the original directory.

For automatic backup after restore or moving a project, use a newly initialized
dedicated backup repository unless an operator has explicitly reviewed and
rebound the old repository's private source registry. An unregistered existing
snapshot is not automatically adopted. Remote Git credentials and `.git` local
configuration are not restored from project content.

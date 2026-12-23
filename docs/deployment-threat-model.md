# Deployment threat model

**Draft; independent review is outstanding.** This document describes the
current local preview and the security work required for the proposed MVP.
It is not a network-deployment guide or evidence that FirProject is production
ready. The preview must remain on loopback and must not be exposed through a
reverse proxy, including on a private network.

## Scope and assets

The target MVP is a small-team, self-hosted application, with one authoritative
server for each project, multiple browser users, HTTPS terminated by a trusted
reverse proxy, and direct or Docker deployment. The existing local-password
and OpenID Connect (OIDC) modes are in scope. User-managed second factors and
additional authentication integrations are post-MVP.

Assets to protect include project content and its history, attachments, time
records, account and role configuration, session material, OIDC credentials,
Git remote credentials, backups, audit records, and service availability.
Project contents and filenames may themselves be sensitive. Git history can
retain information after it is deleted from the latest snapshot.

## Actors and trust boundaries

- **Browser and user to application:** requests, form data, URLs, uploaded
  files, and project content are untrusted. Authenticated users may have
  different privileges. The current preview includes a read-only role; the
  agreed MVP roles instead include an editing project member. Authorization
  must be enforced on the server for every relevant operation.
- **Network and reverse proxy to application:** for the MVP, a trusted operator
  must configure the trusted proxy and public host deliberately. Network
  clients and arbitrary forwarded headers are untrusted. The existing preview
  does not support this deployment boundary.
- **Identity provider to application:** an explicitly configured provider
  authenticates its users; stable subjects are mapped to local accounts.
  Provider configuration and authorized administration are trusted, but
  remote responses, redirects, failures, and changes still require validation.
  Local role enforcement remains the application's responsibility.
- **Application to local filesystem:** project files are the authoritative
  content, not inherently trusted input. An operating-system user able to
  modify the live project or private configuration can bypass application
  permissions; such access must be restricted by deployment permissions.
  External editing while serving remains unsupported.
- **Application to Git backup and remote:** the live project remains
  authoritative. Backup repository configuration and explicitly configured
  credential helpers are trusted operator state; network, remote contents, and
  failures are not. Backup history and credentials require access controls.
- **Administration, backup, and restore:** future settings and restore
  workflows cross privileged boundaries and may affect multiple projects or
  private configuration. First-install setup is planned to use a local web
  flow with a one-time code supplied in the terminal to create the initial
  system administrator; its lifecycle and abuse protections need design and
  independent review. MVP project administrators can add and remove
  existing accounts as project members. Only system administrators create,
  disable, and recover application accounts and assign or revoke system
  administrator roles; at least one active system administrator must remain.
  System administrators and
  relevant project administrators can assign or revoke project administrators.
  System administrators have no automatic application access to projects but
  can assign themselves; the access policy is therefore not a confidentiality
  boundary against them. Any active account may create projects and becomes
  the initial project administrator. A replacement active project administrator
  is required before removing, revoking, or disabling the last one, including
  when account disabling affects multiple projects. Project Git backups may be
  managed by system and relevant project administrators; full-system
  backup/restore is restricted to system administrators and may include
  project content and separately protected private configuration. Permission
  changes and restore operations require audit events. Members can read, create,
  and edit project items, comment, upload attachments, and track their own time.
  Project administrators manage general project settings and can archive or
  delete projects. Archived projects remain readable but unmodifiable until
  restored. Deletion first uses recoverable trash; permanent deletion separately
  requires the project name and confirmation. Trash has no automatic expiry.
  Existing project Git and system backups remain and may retain deleted content.
  System administrators can view system and project audit events; project
  administrators can view only their own projects' events. Operational recovery
  details need agreement. Users may change their local password with
  their current password. Other permissions and operator filesystem access
  must also be considered. Remaining responsibilities and the permission matrix
  are not yet agreed.

## Current preview controls and limits

- The listener is loopback-only, uses local HTTP, checks the exact host, and
  rejects requests with invalid hosts. It must not be treated as a proxy-ready
  server.
- Shared-code access is intended only for local preview. Optional accounts
  provide project-wide editor/viewer roles; the private configuration is
  reloaded for requests and changes invalidate sessions. The agreed MVP role
  names are not implemented; their permissions and recovery model remain open.
- Sessions are in memory with bounded lifetimes and capacity. The current
  server-wide login throttle is designed for local preview, not network
  deployment. Existing CSRF checks, security headers, output escaping, and
  request limits must be retained and tested as features evolve.
- OIDC uses an explicitly configured HTTPS issuer and validated identity tokens,
  with browser-bound login state and an explicit subject mapping. OIDC alone
  does not make the application suitable for network access.
- The current preview limits attachment size, serves attachments as downloads,
  and does not scan them for malware. Treat downloads as untrusted.
- Current `serve` processes coordinate through an exclusive project lock.
  External writers, older binaries, distributed hosts, crashes, and manual lock
  recovery remain operational risks. File sync before publication does not yet
  guarantee crash-safe directory updates or multi-file operations.
- Git snapshots use a separate explicitly initialized repository. Push failures
  are surfaced and retried; remote histories are not pulled or force-pushed.
  The project backup is not a complete system backup or secure erasure.

## MVP risk areas and required controls

These are requirements to design, implement, and verify, not claims about
existing capabilities:

1. **Network identity and transport:** enforce HTTPS, trusted hosts and proxy
   boundaries; validate forwarded headers, secure cookies, OIDC redirects,
   and access paths for direct and container deployments. Reject unsafe
   configurations instead of trusting arbitrary proxy input.
2. **Authentication and authorization:** agree on personas and application
   and project permissions; verify account provisioning, recovery, revocation,
   and access checks server-side. Shared-code mode must never be available for
   network deployment. Review brute-force protections, throttling, session
   lifecycle, and recovery abuse.
3. **Content and attachment isolation:** enforce project boundaries on every
   read and mutation, validate untrusted files and paths, prevent unsafe output
   handling, and maintain explicit download and size restrictions. Do not rely
   on UI visibility as authorization.
4. **Integrity and availability:** coordinate writes and server ownership;
   address crashes, disk-full errors, interrupted operations, orphaned locks,
   and resource exhaustion. Verify recovery without silent data loss.
5. **Backups and restore:** agree on backup scope and privileges; protect
   private configuration and credentials separately from project Git backups.
   Validate backups and test restoration and rollback, including failure cases,
   before destructive changes. Surface errors and stale backup state.
6. **Observability and operations:** protect audit events from unauthorized
   access and avoid logging secrets or unnecessary personal data. Provide
   operational status, safe health/readiness endpoints, incident response,
   credential rotation, and documented least-privilege deployment.
7. **Supply chain and compatibility:** verify release inputs and container
   images, pin or otherwise control dependencies, and test upgrades,
   compatibility, backup/restore, and rollback. Compatibility must not
   preserve insecure defaults or silently discard unknown data.

## Review and release gate

The MVP must include a documented deployment configuration, tests for the
boundaries above, and a review of realistic installation and recovery paths.
Obtain an independent review of the deployment threat model and resolve
release-blocking findings before enabling network access. The roles, recovery
policy, backup scope, proxy trust model, and residual risks need explicit
decisions and documentation. Revisit this model whenever a trust boundary
changes.

Report suspected vulnerabilities privately using the
[security policy](../SECURITY.md), not public issues or this document.

# Individual accounts (local preview)

The loopback-only preview supports local passwords and OpenID Connect (OIDC),
separately or together. This does **not** make it production-ready: it still
uses HTTP, must not be exposed or proxied to a network, and is not a hardened
multi-user deployment. People with filesystem access to the project can bypass
web permissions. The shared-code preview remains available when no
authentication file is specified.

## Private configuration

Create a dedicated directory outside your project **and** outside any Git
repository. On Unix, use mode `0700` for that directory and `0600` for the
configuration file. On Windows, restrict its ACL to the operating-system
account running FirProject. Do not put credentials in the project content,
attachments, source repository, command-line arguments, or backups shared with
project readers.

Run this privately for each local account:

```sh
firproject generate-password
```

It generates a random password and bcrypt hash (cost 12). Deliver the password
privately to its user; copy only the hash into the configuration. The command
does not save either value. Avoid terminal recording and shared output logs.
An output failure means that password should be discarded and generated again.

Create a private JSON file with this structure, replacing the absolute project
path and placeholder:

```json
{
  "project_directory": "/absolute/path/to/your/project",
  "users": [
    {
      "id": "alex",
      "role": "editor",
      "password_hash": "REPLACE_WITH_GENERATED_BCRYPT_HASH"
    }
  ]
}
```

The placeholder is intentionally not accepted as a password hash. IDs are
stable lowercase ASCII identifiers (letters, digits, hyphens; at most 64
characters), not display names or email addresses. Never reassign a former
user's ID to a different person: comments retain that identifier.

Start the server with flags **before** the project path:

```sh
firproject serve --auth-file /private/fir/accounts.json /absolute/path/to/your/project
```

In account mode, there is no shared access-code login or automatic account
registration. The authentication file is bound to the canonical project
directory, so it cannot accidentally grant access to another project.

### Project roles and account operations

Roles apply to the entire project:

| Role | Read items, views, comments, attachments, time records | Create/edit items, move tasks, upload, comment, track own time |
| --- | --- | --- |
| `viewer` | Yes | No |
| `editor` | Yes | Yes |

Both roles can change their own browser theme and sign out. Comment authors
come from the authenticated ID; a submitted author field cannot override it.
Existing `preview` comments and other historical authors are preserved.

Account administration is currently an operator task, not a web permission.
To add an account, append a user entry with a new ID and credentials. To reset a
local password, run `generate-password` again and replace the old hash. To revoke
access, set `"disabled": true`, or remove the user entry. Edit the configuration
privately and replace it atomically, retaining mode `0600`; keep previous hashes
private too. There is no email recovery, self-service password editing, or
web-based account administration yet.

The server rereads the file for every application request. **Any** file-byte
change invalidates all existing sessions and pending OIDC logins; everyone must
sign in again. Missing, invalid, or non-private configuration fails closed
instead of enabling shared-code access. Provider configuration changes require a
server restart. Sessions last at most eight hours and are held in memory;
restarting the server invalidates them. Up to 256 sessions and 100 pending OIDC
flows are retained. Login attempts are limited to ten per minute per server,
shared across users; this deliberately conservative local-preview limit can
temporarily block legitimate sign-ins too.

## OpenID Connect

Use an OIDC provider offering discovery, signed ID tokens, authorization code
flow, and PKCE with `S256` (for example, an appropriately configured Keycloak or
Authentik installation). Its issuer, authorization, token, and signing-key
endpoints must all use HTTPS with certificates trusted by the server/browser.
Issuer matching, signature, audience, and expiry verification are performed by
the maintained `go-oidc` library. The application additionally checks the
request-specific nonce and preconfigured subject mapping.

1. Register an OIDC client at the provider. Use the exact callback URL
   `http://127.0.0.1:8080/oidc/callback`, or the fixed loopback port you choose.
   Do not register wildcard callbacks. The provider must permit that local HTTP
   redirect; the application does not permit a public HTTP callback.
2. Obtain the provider's exact issuer URL and client ID. For a confidential
   client, supply its secret through a private environment variable. Do not
   put the actual secret in this JSON or a shell command stored in history.
   Public clients may omit `client_secret_env` if the provider supports them.
3. Obtain each allowed user's stable OIDC `sub` identifier from the provider's
   administration interface. Do not use email addresses, names, arbitrary
   profile fields, or provider-wide group claims as identity mappings.
4. Add the provider and allowed subject mapping:

```json
{
  "project_directory": "/absolute/path/to/your/project",
  "oidc": {
    "issuer": "https://identity.example/realms/fir",
    "client_id": "fir-project",
    "client_secret_env": "FIR_OIDC_CLIENT_SECRET"
  },
  "users": [
    {
      "id": "alex",
      "role": "editor",
      "oidc_subject": "provider-issued-stable-subject"
    },
    {
      "id": "observer",
      "role": "viewer",
      "password_hash": "REPLACE_WITH_GENERATED_BCRYPT_HASH"
    }
  ]
}
```

Each user can have a password hash, an OIDC subject, or both. Subjects must be
unique within the configured issuer; unmapped or disabled users are denied.
The same subject at a different issuer is not the same identity. Only the
operator-managed `role` grants project permissions. When replacing an issuer,
review and replace **all** subject mappings rather than carrying them over.

After supplying any required secret through your private environment, start:

```sh
firproject serve --auth-file /private/fir/accounts.json --port 8080 /absolute/path/to/your/project
```

The sign-in page offers both local and OIDC sign-in. OIDC requests use an
expiring, single-use state, a browser-bound HttpOnly SameSite=Lax callback
cookie, a nonce, and PKCE. Normal application cookies remain SameSite=Strict.
Only the `openid` scope is requested; provider access/refresh tokens are not
saved, added to URLs, or written into project content. Sign-out invalidates the
local session, **not** the provider's SSO session. Disabling an account only at
the provider does not immediately revoke an existing FirProject session;
disable it in the local configuration for immediate request-time revocation.

Startup discovery and token/key requests are bounded and HTTPS-only.
Authentication problems produce a generic browser error; server logs identify
rejected OIDC sign-ins without logging tokens, passwords, or provider responses.

## Planned authentication provider coverage

The first deployable MVP retains the existing local-password and OpenID
Connect modes, with UI-based account administration and recovery. Additional
provider integrations are post-MVP work.

The goal is to support a broad range of authentication provider types beyond
the current local-password and OpenID Connect options. The exact provider
types, protocols, requirements, and priorities must be discussed and agreed
before selecting or implementing additional integrations. No additional
provider integration has been chosen yet.

See [the development checklist](../README.md#planned-features) for this planned
work and the related administration and security requirements.

## Planned second-factor authentication

Application-managed second-factor authentication is planned for after the
first MVP release, not currently implemented or required for that MVP.
The MVP must still pass its authentication and network-security release gates;
see [the MVP checklist](../README.md#mvp-release-checklist).
Users should later be able to enroll and manage both of the following through
their security settings in the UI:

- TOTP authenticator applications.
- Security keys using WebAuthn/FIDO2 as a second factor.

The design must include secure enrollment, revocation and replacement of
authenticators, and account recovery when a device is lost or unavailable.
Recovery options, such as single-use recovery codes, must protect against
account takeover rather than bypass second-factor protections.

Agree on the enrollment and recovery policies, and how application-managed
second factors interact with external identity providers, before implementation.
These planned capabilities do not relax the current local-only restriction.

## Still required before network deployment

- A deliberate TLS/reverse-proxy and trusted-host configuration, intended to
  support running behind proxies such as nginx, Caddy, or Traefik. This is
  planned, not current support.
- Hardened network-facing throttling and operational/session lifecycle review.
- Operator-friendly account provisioning, recovery, and administrative UI.
- Deployment, backup/restore, and credential-rotation guidance covering real
  infrastructure and an independently reviewed threat model.

Keep the loopback binding and no-proxy restriction until these are addressed.

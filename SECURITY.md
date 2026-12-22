# Security Policy

## Development status and risk

**Fir Project is under active development. It is experimental, risky to use in
its current state, and not suitable for production. Do not use it to manage
production, sensitive, or irreplaceable data.**

Security is a fundamental requirement, and development follows a
**security-first** principle: safe defaults, least privilege, explicit trust
boundaries, and preserving protections take priority over feature delivery or
convenience. This is a development commitment, not a guarantee that the current
software is secure. Undiscovered vulnerabilities, incomplete protections, data
loss, and breaking changes remain possible.

The current preview is for isolated local evaluation only:

- Keep it bound to `127.0.0.1`. Never expose or proxy it to a network, including
  a private LAN or the public internet.
- Individual accounts and OpenID Connect do not make network deployment safe
  or supported. The preview uses local plain HTTP.
- Use disposable test projects and synthetic data, with independent backups
  for anything you need to keep.
- Run only one server per project and do not edit project files externally
  while it is serving them.
- Treat project content and attachments as untrusted. Attachments are not
  malware-scanned.
- Keep account files, credentials, access codes, and tokens out of project
  content, Git backups, public issues, and logs shared with others.

See the [README](README.md#safety-and-limitations),
[authentication documentation](docs/authentication.md), and
[Git backup documentation](docs/git-backup.md) for additional restrictions.

## Supported versions

There is currently no production-supported release or long-term security
maintenance commitment. Security fixes target the latest development state on
the default branch; older commits are not maintained as separate security
release lines.

Reports about any version are welcome. Include the affected commit or version
and, if safe and practical, whether the issue also occurs on the latest
development state. A newer commit is not a production-readiness guarantee.

## Reporting a vulnerability

Send suspected security issues privately to
**[info@firproject.com](mailto:info@firproject.com)**.
Use a subject such as **`[SECURITY] Fir Project: short issue summary`**.
You do not need a complete diagnosis to report a concern.

Do not disclose exploitable details in public issues, discussions, or pull
requests before coordinating with the maintainers.

Please include, where available:

1. **Summary and impact:** what can go wrong, the affected component, and the
   possible effect on confidentiality, integrity, or availability.
2. **Affected version:** release identifier or full Git commit, and any local
   modifications relevant to the issue.
3. **Environment:** operating system, Go version if built from source, browser
   if relevant, deployment method, and relevant sanitized configuration.
4. **Preconditions:** required account role, authentication mode, access level,
   or other conditions needed to trigger the issue.
5. **Reproduction:** minimal, numbered steps using synthetic data, expected
   versus actual behavior, and a minimal proof of concept if needed.
6. **Evidence:** relevant redacted logs, error messages, screenshots, or sample
   files. Remove passwords, tokens, cookies, access codes, private keys,
   personal information, and real project content.
7. **Additional context:** affected versions tested, possible mitigations or a
   proposed fix, and whether the issue has already been disclosed elsewhere.
8. **Follow-up and credit:** how to contact you and whether you would like to
   be credited or remain anonymous in any public advisory.

Do not assume email is end-to-end encrypted. If a report requires particularly
sensitive material, start with a redacted summary and ask to arrange an
appropriate transfer method rather than sending secrets.

## Responsible testing and coordinated disclosure

- Test only systems you own or have explicit permission to assess, preferably
  an isolated local instance with disposable data.
- Do not access other people's data, disrupt services, or perform destructive
  testing. If you encounter unrelated private data, stop and report the issue
  without collecting or distributing that data.
- Give maintainers an opportunity to investigate and coordinate fixes and
  disclosure. Discuss publication timing and any attribution privately.

Maintainers will aim to acknowledge reports, investigate, and communicate next
steps on a best-effort basis. Response and fix timelines cannot be guaranteed
at this stage; the project does not provide a security support SLA.

# Security policy

## Supported versions

Security fixes go to the latest release in the current `0.1.x` line. Older
builds are not maintained.

## Reporting a vulnerability

Use GitHub's **private vulnerability reporting** on this repository (Security →
Report a vulnerability). Please do not open a public issue for an exploitable
bug, and do not include `SONCORE_SECRET_KEY`, admin passwords, session cookies,
API keys or full environment files in a report.

Include, where possible:

- the version and build features (`soncore -version`),
- whether the server is behind a proxy (`SONCORE_TRUST_PROXY`),
- the request or UI action that triggers it,
- the smallest reproduction you can manage.

You will get an acknowledgement as soon as the report is seen; this is a
volunteer project, so response times are best-effort.

## Scope

Things worth reporting:

- authentication or authorisation bypass (`/rest`, `/api`, sharing, sessions),
- path traversal or arbitrary file read through streaming, artwork, lyrics or
  cover ids,
- SSRF or injection through the external lyrics/art providers,
- secret leakage in logs, error pages, playlists or the SPA,
- XSS or CSRF in the embedded UI,
- SQL injection or unsafe handling of user-supplied ids and parameters.

Out of scope: denial of service through a deliberately huge local library,
missing hardening headers that do not enable an exploit, and issues that require
an already-compromised host.

## Design notes that matter

- Mutating `/api/*` requests require `Content-Type: application/json` and a
  `SameSite=Strict` session cookie; that is the CSRF defence.
- The process is expected to bind to loopback behind TLS-terminating NGINX.
- Subsonic legacy `p=` auth is refused over cleartext HTTP unless explicitly
  enabled.
- The vault key (`SONCORE_SECRET_KEY`) protects sealed Subsonic passwords and
  Last.fm session keys; losing it invalidates both.

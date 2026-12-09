# Contributing to Soncore

Thanks for taking the time. This project is deliberately small in surface area
(one binary, SQLite, no sidecars) and strict about failure modes; the rules in
[AGENTS.md](AGENTS.md) are the short version of what "done" means here.

## Before you start

- For anything larger than a bug fix, open an issue first so we can agree on the
  shape before you write code.
- Read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and, if your change is
  visible to users, [docs/WEBUI.md](docs/WEBUI.md).
- New dependencies need a justification and a note in
  [docs/DECISIONS.md](docs/DECISIONS.md); check
  [THIRD_PARTY.md](THIRD_PARTY.md) for the ones already in use.

## Branch model

`main` is the release branch: tagged, protected, and only merged from
`develop` (or a hotfix). `develop` is the integration branch and stays as close
to `main` as possible.

- **Day-to-day work commits to `develop`.** Use a short-lived topic branch
  (`feat/...`, `fix/...`, `docs/...`) only when a change is large or risky
  enough to isolate; merge it back into `develop`.
- Keep `develop` within about one release or one week of `main`. Do not let a
  topic branch live for weeks; merge early or split it.
- Release or coherent milestone: merge `develop` into `main`, bump the version
  references, run the full checks, then tag `main`.
- Hotfix: branch from `main`, PR into `main`, then merge `main` back into
  `develop` so the fix is not lost.
- Never tag `develop`, never force-push `main`/`develop`, and do not use a
  second long-lived branch per subsystem.
- Do **not** delete `develop` when merging `develop` into `main`.
  `--delete-branch` is only for topic branches; deleting the integration branch
  loses the release merge point.

The release script only runs from a clean `main`; that is deliberate. See
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md#branch-model) for the release
sequence.

## Development

Requirements: Go 1.26+, `gcc`/`cgo`, `ffmpeg`/`ffprobe`, Rust stable for the
compute plane. Node is only needed to rebuild the UI.

```bash
make build          # Go + DSP stub; works without Rust
make test           # go test ./...
make check          # vet + tests + Rust tests
make check-dsp      # Rust build + tagged tests
make web            # rebuild the embedded UI (then make build)
```

Rules that are easy to break by accident:

- `go build ./...` and `go test ./...` must pass **without Rust installed**.
- Rust functions are synchronous, panic-contained, and spawn no threads; every
  allocation crossing FFI has an explicit free.
- Migrations are append-only.
- Streaming defaults to direct play; `-vn` on every transcode.
- Prompts never become numeric filters.

## Commits

- Conventional prefixes (`feat:`, `fix:`, `docs:`, `chore:`, `feat(rust):` …).
- One focused change per commit; do not mix formatting across subsystems.
- Sign off every commit:

  ```bash
  git commit -s -m "fix(api): …"
  ```

  The sign-off certifies the [Developer Certificate of Origin 1.1](https://developercertificate.org/):
  you wrote the change, or have the right to submit it, and it may be
  distributed under the project licence.

## Licensing of contributions

- Contributions are accepted under **AGPL-3.0**, the project licence.
- We use the **DCO, not a CLA**, today. That keeps contributing simple, but it
  also means relicensing the project later would require every contributor's
  permission. For a substantial contribution we may ask for an additional
  relicensing grant at review time; you are free to decline and keep the DCO
  path.
- Do not paste code from a project with an incompatible licence. MPL-2.0 and
  permissive licences are generally fine; check with the maintainer if unsure.

## Reporting

- Bugs: GitHub issue with the version (`soncore -version`), build features
  (`stub`/`dsp`/`dsp+embed`), library size and relevant log lines.
- Security: use GitHub's private vulnerability reporting; please do not open a
  public issue for an exploitable bug.

## Conduct

Assume good faith, criticise code not people, and keep the discussion about the
library and the listener. There is no separate code-of-conduct document; the
expectation is simply that this stays a place people are happy to contribute to.

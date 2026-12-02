## What and why

<!-- One paragraph. Link the issue if there is one. -->

## Checks

- [ ] `make vet test` passes (Go-only, no Rust required)
- [ ] `make check-dsp` or `cargo test` passes if Rust changed
- [ ] `make web && make build` if the UI changed (dist is embedded)
- [ ] `make bundle-check` if the UI changed
- [ ] Docs updated in the right place (README / DEVELOPMENT / DECISIONS / ARCHITECTURE)
- [ ] No new dependency, or it is justified and recorded in `docs/DECISIONS.md` and `THIRD_PARTY.md`
- [ ] Commits are signed off (`git commit -s`, DCO)

## Notes for the reviewer

<!-- Anything risky, anything you tried, anything you deliberately left out. -->

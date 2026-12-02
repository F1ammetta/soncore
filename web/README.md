# Soncore Web UI

Svelte 5 (Runes) + TypeScript + Vite + Tailwind CSS v4.

```bash
npm install       # once
npm run dev       # dev server on :5173, proxies nothing: run the Go server too
npm run build     # -> dist/
npm run check     # svelte-check + tsc
```

`make web` (from the repo root) builds this into `internal/webui/dist` so the Go
binary can embed it; then `make build` produces the single binary.

## Conventions

* Runes only (`$state`, `$derived`, `$effect`, `$props`); no stores.
* All network access goes through `src/lib/api.ts`. It sends cookies and
  dispatches `soncore:unauthorized` on 401, which `App.svelte` turns into the
  login screen.
* Audio is owned exclusively by `src/lib/player.svelte.ts`. Components call
  methods on the exported `player`; nothing else touches `<audio>`.
* Design tokens live in `src/app.css` (`--color-surface-*`, `--color-accent`,
  and the runtime `--ambient-*` pair set by cover-art extraction).
* Read `../docs/WEBUI.md` before adding a screen.

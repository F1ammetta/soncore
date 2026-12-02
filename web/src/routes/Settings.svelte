<script lang="ts">
  import { onMount, onDestroy } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { api, subsonic, type ScanStatus, type Stats } from '../lib/api'
  import { fmtTime } from '../lib/format'
  import { player, type Quality } from '../lib/player.svelte'
  import { toast } from '../lib/toast.svelte'

  let { username, onlogout }: { username: string; onlogout: () => void } = $props()

  let stats = $state<Stats | null>(null)
  let scan = $state<ScanStatus | null>(null)
  let version = $state('')
  let loading = $state(true)
  let error = $state<string | null>(null)
  let starting = $state(false)
  let poll: ReturnType<typeof setInterval> | null = null

  onMount(() => {
    setPageTitle('Settings')
    void load()
    poll = setInterval(() => void refreshScan(), 5000)
  })

  onDestroy(() => {
    if (poll) clearInterval(poll)
  })

  async function load() {
    loading = true
    error = null
    try {
      const [s, sc, ping] = await Promise.allSettled([api.stats(), api.scan(), subsonic.ping()])
      if (s.status === 'fulfilled') stats = s.value
      if (sc.status === 'fulfilled') scan = sc.value
      if (ping.status === 'fulfilled') version = ping.value.serverVersion ?? ping.value.version
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load settings'
    } finally {
      loading = false
    }
  }

  async function refreshScan() {
    if (!scan?.scanning) return
    try {
      scan = await api.scan()
      if (!scan.scanning) {
        toast.success('Scan finished')
        stats = await api.stats()
      }
    } catch {
      /* transient */
    }
  }

  async function startScan() {
    starting = true
    try {
      scan = await api.startScan()
      toast.success('Scan started')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not start the scan')
    } finally {
      starting = false
    }
  }

  const pct = (part: number | undefined, total: number | undefined) =>
    total && part != null ? Math.round((part / total) * 100) : 0
</script>

<div class="mx-auto w-full max-w-4xl px-4 py-6 sm:px-6">
  <h1 id="page-title" tabindex="-1" class="mb-5 text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">Settings</h1>

  {#if error}
    <p class="mb-3 text-sm text-red-300" role="alert">{error}</p>
  {/if}

  <div class="space-y-8">
    <section aria-labelledby="account-heading" class="rounded-2xl border border-line bg-surface-1/60 p-4">
      <h2 id="account-heading" class="mb-3 text-sm font-medium text-ink">Account</h2>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <p class="text-sm text-ink-dim">
          Signed in as <span class="font-mono text-xs text-ink">{username}</span>
        </p>
        <button
          type="button"
          onclick={onlogout}
          class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-red-500/40 hover:text-red-300"
        >Sign out</button>
      </div>
    </section>

    <section aria-labelledby="library-heading" class="rounded-2xl border border-line bg-surface-1/60 p-4">
      <div class="mb-3 flex items-center justify-between gap-2">
        <h2 id="library-heading" class="text-sm font-medium text-ink">Library and indexer</h2>
        <button
          type="button"
          onclick={startScan}
          disabled={starting || scan?.scanning}
          class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
        >{scan?.scanning ? 'Scanning…' : starting ? 'Starting…' : 'Scan now'}</button>
      </div>

      {#if scan}
        <dl class="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
          <div>
            <dt class="text-[11px] uppercase tracking-wider text-ink-dim">Status</dt>
            <dd class="text-ink">{scan.scanning ? 'Scanning' : 'Idle'}</dd>
          </div>
          <div>
            <dt class="text-[11px] uppercase tracking-wider text-ink-dim">Tracks indexed</dt>
            <dd class="font-mono text-xs text-ink tabular">{scan.count.toLocaleString()}</dd>
          </div>
          <div>
            <dt class="text-[11px] uppercase tracking-wider text-ink-dim">Last scan</dt>
            <dd class="text-xs text-ink">{scan.lastScan ? fmtTime(Math.max(0, Date.now() / 1000 - scan.lastScan)) + ' ago' : 'never'}</dd>
          </div>
          <div>
            <dt class="text-[11px] uppercase tracking-wider text-ink-dim">Folders</dt>
            <dd class="font-mono text-xs text-ink tabular">{scan.folderCount}</dd>
          </div>
        </dl>
        {#if scan.current}
          <p class="mt-2 truncate font-mono text-[11px] text-ink-dim">{scan.current}</p>
        {/if}
        {#if scan.error}
          <p class="mt-2 text-xs text-red-300">{scan.error}</p>
        {/if}
      {/if}

      {#if stats}
        <div class="mt-4 space-y-2">
          {#each [
            { label: 'Analysis', part: stats.library.analysed, total: stats.library.tracks },
            { label: 'Embeddings', part: stats.library.embedded, total: stats.library.tracks },
          ] as row (row.label)}
            <div class="flex items-center gap-2">
              <span class="w-20 shrink-0 text-[11px] text-ink-dim">{row.label}</span>
              <div class="h-1.5 flex-1 overflow-hidden rounded-full bg-surface-2">
                <div
                  class="h-full rounded-full bg-accent/70"
                  style="width: {pct(row.part, row.total)}%"
                ></div>
              </div>
              <span class="w-16 text-right font-mono text-[10px] text-ink-dim tabular">
                {row.part?.toLocaleString() ?? 0}/{row.total?.toLocaleString() ?? 0}
              </span>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <section aria-labelledby="playback-heading" class="rounded-2xl border border-line bg-surface-1/60 p-4">
      <h2 id="playback-heading" class="mb-3 text-sm font-medium text-ink">Playback</h2>
      <label class="flex items-center justify-between gap-3 text-sm text-ink-dim">
        <span>Stream quality</span>
        <select
          value={player.quality}
          onchange={(e) => player.setQuality((e.currentTarget as HTMLSelectElement).value as Quality)}
          class="rounded-lg border border-line bg-surface-2 px-2 py-1.5 text-xs text-ink focus:border-accent focus:outline-none"
        >
          <option value="direct">Direct play (no transcode)</option>
          <option value="opus160">Opus 160 kbps</option>
          <option value="opus96">Opus 96 kbps</option>
        </select>
      </label>
      <p class="mt-2 text-[11px] text-ink-dim">
        Direct play streams the original file with range requests; transcoding runs on the server and keeps
        the same seek position.
      </p>
    </section>

    <section aria-labelledby="about-heading" class="rounded-2xl border border-line bg-surface-1/60 p-4">
      <h2 id="about-heading" class="mb-3 text-sm font-medium text-ink">About</h2>
      <dl class="grid grid-cols-2 gap-3 text-sm">
        <div>
          <dt class="text-[11px] uppercase tracking-wider text-ink-dim">Server</dt>
          <dd class="font-mono text-xs text-ink">{version || '—'}</dd>
        </div>
        {#if stats}
          <div>
            <dt class="text-[11px] uppercase tracking-wider text-ink-dim">Library</dt>
            <dd class="font-mono text-xs text-ink tabular">
              {stats.library.tracks.toLocaleString()} tracks · {stats.library.albums.toLocaleString()} albums
            </dd>
          </div>
        {/if}
      </dl>
      <p class="mt-3 text-[11px] text-ink-dim">
        <a class="text-accent hover:underline" href="https://soncore.net" target="_blank" rel="noreferrer">soncore.net</a>
        · API: <code class="font-mono">/rest</code> (OpenSubsonic 1.16.1) and <code class="font-mono">/api</code>
      </p>
    </section>
  </div>
</div>

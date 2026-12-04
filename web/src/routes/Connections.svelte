<script lang="ts">
  import { setPageTitle } from '../lib/title.svelte'
  import { api, type ScrobblerStatus } from '../lib/api'

  let lastfm = $state<ScrobblerStatus | null>(null)
  let loading = $state(true)
  let error = $state<string | null>(null)
  let busy = $state(false)
  let linkToken = $state('')

  // The callback redirects here with ?lastfm=connected|error.
  const params = new URLSearchParams(typeof location === 'undefined' ? '' : location.search)
  let notice = $state<string | null>(
    params.get('lastfm') === 'connected'
      ? 'Last.fm connected. New plays will be scrobbled.'
      : params.get('lastfm') === 'error'
        ? 'Last.fm could not be connected. Try again.'
        : null,
  )

  $effect(() => {
    setPageTitle('Connections')
    void load()
  })

  async function load() {
    try {
      lastfm = (await api.scrobblers()).lastfm
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load connections'
    } finally {
      loading = false
    }
  }

  async function connect() {
    busy = true
    error = null
    try {
      const { url } = await api.connectLastFM()
      // Same-tab redirect: Last.fm returns to the server callback, which
      // completes the link and redirects back here with ?lastfm=connected.
      window.location.assign(url)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not start the Last.fm login'
    } finally {
      busy = false
    }
  }

  async function finishWithToken() {
    if (!linkToken.trim()) return
    busy = true
    error = null
    try {
      const { username } = await api.completeLastFM(linkToken.trim())
      linkToken = ''
      notice = `Last.fm connected as ${username}.`
      await load()
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not complete the connection'
    } finally {
      busy = false
    }
  }

  async function disconnect() {
    if (!confirm('Disconnect Last.fm? New plays will stop being scrobbled.')) return
    busy = true
    try {
      await api.disconnectLastFM()
      await load()
      notice = 'Last.fm disconnected.'
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not disconnect'
    } finally {
      busy = false
    }
  }
</script>

<div class="mx-auto max-w-2xl px-4 py-6 sm:px-6">
  <header class="mb-5">
    <h1 class="text-2xl font-semibold tracking-tight text-ink">Connections</h1>
    <p class="mt-1 text-sm text-ink-dim">
      Send what you play to external services. Scrobbles are queued and retried,
      so an outage does not lose them.
    </p>
  </header>

  {#if error}
    <p class="mb-3 rounded-lg border border-red-400/30 bg-red-400/10 px-3 py-2 text-xs text-red-300">{error}</p>
  {/if}
  {#if notice}
    <p class="mb-3 rounded-lg border border-accent/30 bg-accent/10 px-3 py-2 text-xs text-accent">{notice}</p>
  {/if}

  {#if loading || !lastfm}
    <p class="py-10 text-center text-sm text-ink-faint">Loading…</p>
  {:else}
    <section class="rounded-xl border border-line bg-surface-1/50 p-4">
      <div class="flex flex-wrap items-center gap-3">
        <span class="grid h-10 w-10 place-items-center rounded-lg bg-[#b90000]/15 text-[#ff5b5b]">
          <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor">
            <path d="M10.6 15.3c-.5-.7-1-1.5-1.7-2.2-.9-.9-1.9-1.3-3-1.1-1 .2-1.6 1.2-1.5 2.4.1 1.5 1 2.4 2.4 2.4.9 0 1.6-.5 2-1.3l.9 1.5c-.7 1.1-1.8 1.7-3.1 1.7C3.9 18.7 2 17 2 14.7c0-2.2 1.6-3.9 3.9-4.2 1.8-.2 3.2.5 4.5 1.8.9.9 1.5 1.9 2.1 2.8.3.4.6.8.9 1.1.6.6 1.3.8 2 .7.8-.1 1.3-.7 1.4-1.5.1-1.1-.5-1.9-1.7-2.1-.4-.1-.9 0-1.3.2l-.6-1.5c.7-.4 1.5-.6 2.3-.5 2.2.2 3.6 1.8 3.5 3.8-.1 1.9-1.5 3.3-3.6 3.5-1.6.1-2.9-.5-3.8-1.7l-1-1.5Z" />
          </svg>
        </span>
        <div class="min-w-0 flex-1">
          <p class="text-sm text-ink">Last.fm</p>
          <p class="text-[11px] text-ink-faint">
            {#if !lastfm.configured}
              Not configured on this server (SONCORE_LASTFM_API_KEY / SONCORE_LASTFM_SECRET).
            {:else if lastfm.connected}
              Connected as <span class="text-ink-dim">{lastfm.username}</span>.
            {:else}
              Not connected.
            {/if}
          </p>
        </div>
        {#if lastfm.configured}
          {#if lastfm.connected}
            <button
              type="button"
              onclick={disconnect}
              disabled={busy}
              class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:bg-surface-2 hover:text-ink disabled:opacity-40"
            >Disconnect</button>
          {:else}
            <button
              type="button"
              onclick={connect}
              disabled={busy}
              class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0 disabled:opacity-40"
            >{busy ? 'Opening…' : 'Connect Last.fm'}</button>
          {/if}
        {/if}
      </div>
      {#if !lastfm.connected && lastfm.configured}
        <p class="mt-3 border-t border-line/60 pt-2 text-[11px] text-ink-faint">
          Connect opens Last.fm in this tab and returns here when you approve access.
        </p>
        <details class="mt-1 text-[11px] text-ink-faint">
          <summary class="cursor-pointer select-none text-ink-dim hover:text-ink">
            Redirect not returning? Use a token instead
          </summary>
          <p class="mt-2">
            Only needed when Last.fm is configured to return to a different
            callback. Approve Soncore on Last.fm, then paste the address the
            browser landed on (or just the <span class="font-mono">token=…</span>
            value) here.
          </p>
          <div class="mt-2 flex gap-2">
            <input
              bind:value={linkToken}
              placeholder="https://…/callback?token=… or the token"
              autocomplete="off"
              spellcheck="false"
              class="min-w-0 flex-1 rounded-lg border border-line bg-surface-0 px-3 py-1.5 font-mono text-xs text-ink outline-none focus:border-accent/60"
            />
            <button
              type="button"
              onclick={finishWithToken}
              disabled={busy || !linkToken.trim()}
              class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
            >Finish</button>
          </div>
        </details>
      {/if}
      {#if lastfm.connected}
        <p class="mt-3 border-t border-line/60 pt-2 text-[11px] text-ink-faint">
          Plays longer than half the track (or four minutes) are submitted once,
          even when a client sends both a scrobble and a playback report.
        </p>
      {/if}
    </section>
  {/if}
</div>

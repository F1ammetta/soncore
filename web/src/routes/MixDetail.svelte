<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { api, type Artist, type Mix, type MixStep } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Modal from '../components/Modal.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { id }: { id: string } = $props()

  let mix = $state<Mix | null>(null)
  let steps = $state<MixStep[]>([])
  let space = $state('')
  let artists = $state<Artist[]>([])
  let loading = $state(true)
  let saving = $state(false)
  let busy = $state(false)
  let playlistId = $state('')
  let error = $state<string | null>(null)
  let dirty = $state(false)
  let confirmingDelete = $state(false)

  let name = $state('')
  let promptText = $state('')
  let diversity = $state(0.45)
  let energyMin = $state<number | null>(null)
  let energyMax = $state<number | null>(null)
  let bpmMin = $state<number | null>(null)
  let bpmMax = $state<number | null>(null)
  let refreshInterval = $state(0)
  let seedIds = $state<string[]>([])
  let includeIds = $state<string[]>([])
  let seedQuery = $state('')
  let includeQuery = $state('')

  onMount(() => {
    void load(id)
    void api
      .artists()
      .then((res) => (artists = res.artists))
      .catch(() => {})
  })

  async function load(mixId: string) {
    loading = true
    error = null
    try {
      const res = await api.mix(mixId, 25)
      mix = res.mix
      steps = res.tracks
      space = res.space
      playlistId = res.playlistId ?? ''
      name = res.mix.name
      promptText = res.mix.promptText ?? ''
      diversity = res.mix.diversityFactor
      energyMin = res.mix.energyMin ?? null
      energyMax = res.mix.energyMax ?? null
      bpmMin = res.mix.bpmMin ?? null
      bpmMax = res.mix.bpmMax ?? null
      refreshInterval = res.mix.refreshIntervalMins
      seedIds = [...res.mix.seedArtistIds]
      includeIds = [...res.mix.includeArtistIds]
      dirty = false
      setPageTitle(res.mix.name || 'Mix')
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load the mix'
    } finally {
      loading = false
    }
  }

  function markDirty() {
    dirty = true
  }

  async function save() {
    if (!mix) return
    saving = true
    error = null
    try {
      await api.updateMix(mix.id, {
        name,
        // Always send the prompt: it is what makes a prompt mix regenerate the
        // same way, and the field is visible in this editor.
        promptText,
        seedArtistIds: seedIds,
        includeArtistIds: includeIds,
        diversityFactor: diversity,
        refreshIntervalMins: refreshInterval,
        energyMin: energyMin ?? undefined,
        energyMax: energyMax ?? undefined,
        bpmMin: bpmMin ?? undefined,
        bpmMax: bpmMax ?? undefined,
      })
      toast.success('Mix saved')
      await load(mix.id)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not save'
    } finally {
      saving = false
    }
  }

  async function publish() {
    if (!mix) return
    busy = true
    try {
      const res = await api.publishMix(mix.id)
      playlistId = res.playlistId
      toast.success(`Published a ${res.trackCount}-track playlist`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'publish failed')
    } finally {
      busy = false
    }
  }

  async function unpublish() {
    if (!mix) return
    busy = true
    try {
      await api.unpublishMix(mix.id)
      playlistId = ''
      toast.success('Playlist removed')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'unpublish failed')
    } finally {
      busy = false
    }
  }

  async function refreshPublished() {
    if (!mix) return
    busy = true
    try {
      const res = await api.refreshMix(mix.id)
      toast.success(`Playlist regenerated (${res.trackCount} tracks)`)
      await load(mix.id)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'refresh failed')
    } finally {
      busy = false
    }
  }

  async function regenerate() {
    if (!mix) return
    if (dirty) {
      toast.push('Save your changes first, then regenerate.')
      return
    }
    await load(mix.id)
    toast.success('Recomputed from the saved definition')
  }

  async function destroy() {
    if (!mix) return
    busy = true
    try {
      await api.deleteMix(mix.id)
      toast.success('Mix deleted')
      router.go('/mixes')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not delete the mix')
    } finally {
      busy = false
    }
  }

  function playAll() {
    if (steps.length > 0) player.setQueue(steps.map((s) => s.track), 0)
  }

  const seedNames = $derived(
    (mix?.seedArtistIds ?? [])
      .map((sid) => artists.find((a) => a.id === sid)?.name)
      .filter(Boolean) as string[],
  )

  function suggestions(query: string, selected: string[]) {
    const term = query.trim().toLowerCase()
    return artists
      .filter((a) => !selected.includes(a.id))
      .filter((a) => (term ? a.name.toLowerCase().includes(term) : false))
      .slice(0, 8)
  }

  function addArtist(which: 'seed' | 'include', id: string) {
    if (which === 'seed') {
      if (!seedIds.includes(id)) seedIds = [...seedIds, id]
      seedQuery = ''
    } else {
      if (!includeIds.includes(id)) includeIds = [...includeIds, id]
      includeQuery = ''
    }
    markDirty()
  }

  function removeArtist(which: 'seed' | 'include', id: string) {
    if (which === 'seed') seedIds = seedIds.filter((v) => v !== id)
    else includeIds = includeIds.filter((v) => v !== id)
    markDirty()
  }

  const artistName = (id: string) => artists.find((a) => a.id === id)?.name ?? id

  function num(e: Event): number | null {
    const raw = (e.currentTarget as HTMLInputElement).value
    return raw === '' ? null : Number(raw)
  }
</script>

<div class="mx-auto w-full max-w-5xl px-4 py-6 sm:px-6">
  <button type="button" onclick={() => router.go('/mixes')} class="mb-4 text-xs text-ink-dim hover:text-accent">
    ← All mixes
  </button>

  {#if loading}
    <Skeleton rows={6} />
  {:else if error && !mix}
    <div class="rounded-xl border border-red-500/30 bg-red-950/20 px-4 py-3 text-sm text-red-200">
      {error}
      <button type="button" class="ml-2 text-xs underline" onclick={() => void load(id)}>Retry</button>
    </div>
  {:else if mix}
    <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
      <div class="min-w-0">
        <h1 id="page-title" tabindex="-1" class="truncate text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">
          {name || 'Untitled mix'}
        </h1>
        <p class="mt-1 text-sm text-ink-dim">
          {steps.length} tracks · {space} space{#if seedNames.length} · seeds: {seedNames.slice(0, 3).join(', ')}{/if}
        </p>
        {#if promptText}
          <p class="mt-1 max-w-2xl truncate text-xs italic text-ink-dim">“{promptText}”</p>
        {/if}
      </div>
      <div class="flex flex-wrap items-center gap-2">
        {#if playlistId}
          <a
            href="/playlists/{playlistId}"
            onclick={(e) => followLink(e, `/playlists/${playlistId}`)}
            class="rounded-full bg-accent/10 px-2 py-1 text-[11px] text-accent hover:bg-accent/20"
          >In Subsonic</a>
          <button
            type="button"
            onclick={refreshPublished}
            disabled={busy}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >Refresh playlist</button>
          <button
            type="button"
            onclick={unpublish}
            disabled={busy}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-red-500/40 hover:text-red-300 disabled:opacity-40"
          >Unpublish</button>
        {:else}
          <button
            type="button"
            onclick={publish}
            disabled={busy || steps.length === 0}
            class="rounded-lg border border-accent/40 bg-accent/10 px-3 py-1.5 text-xs font-medium text-accent hover:bg-accent/20 disabled:opacity-40"
          >{busy ? 'Publishing…' : 'Publish to Subsonic'}</button>
        {/if}
        <button
          type="button"
          onclick={playAll}
          disabled={steps.length === 0}
          class="rounded-lg bg-accent/15 px-3 py-1.5 text-xs font-medium text-accent hover:bg-accent/25 disabled:opacity-40"
        >Play all</button>
        <button
          type="button"
          onclick={regenerate}
          class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
        >Recompute</button>
        <button
          type="button"
          onclick={save}
          disabled={saving || !dirty}
          class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
        >{saving ? 'Saving…' : 'Save'}</button>
        <button
          type="button"
          onclick={() => (confirmingDelete = true)}
          class="rounded-lg border border-line px-2 py-1.5 text-xs text-ink-dim hover:border-red-500/40 hover:text-red-300"
          aria-label="Delete mix"
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
            <path d="M4 7h16M9 7V4h6v3m-8 0 1 13h8l1-13" />
          </svg>
        </button>
      </div>
    </header>

    {#if error}
      <p class="mb-3 text-xs text-red-300" role="alert">{error}</p>
    {/if}

    <section class="mb-6 grid grid-cols-1 gap-4 rounded-xl border border-line bg-surface-1/50 p-4 sm:grid-cols-2" aria-label="Mix definition">
      <label class="block sm:col-span-2">
        <span class="mb-1 block text-xs text-ink-dim">Name</span>
        <input
          bind:value={name}
          oninput={markDirty}
          class="w-full rounded-lg border border-line bg-surface-0 px-3 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
        />
      </label>

      <label class="block sm:col-span-2">
        <span class="mb-1 block text-xs text-ink-dim">Prompt (regenerates the mix through the hybrid retriever)</span>
        <textarea
          bind:value={promptText}
          oninput={markDirty}
          rows="2"
          placeholder="e.g. ethereal forest folk, late-night Cure"
          class="w-full resize-y rounded-lg border border-line bg-surface-0 px-3 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
        ></textarea>
      </label>

      <label class="block sm:col-span-2">
        <span class="mb-1 flex items-center justify-between text-xs text-ink-dim">
          <span>Diversity</span>
          <span class="font-mono text-ink-dim">{Math.round(diversity * 100)}%</span>
        </span>
        <input
          type="range"
          min="0"
          max="1"
          step="0.05"
          value={diversity}
          oninput={(e) => {
            diversity = Number((e.currentTarget as HTMLInputElement).value)
            markDirty()
          }}
          class="w-full"
        />
        <span class="mt-1 block text-[11px] text-ink-dim">0% stays on the seed; 100% explores.</span>
      </label>

      <div class="grid grid-cols-2 gap-3">
        <label class="block">
          <span class="mb-1 block text-xs text-ink-dim">Energy min</span>
          <input
            type="number" min="0" max="1" step="0.05" value={energyMin ?? ''}
            oninput={(e) => { energyMin = num(e); markDirty() }}
            class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          />
        </label>
        <label class="block">
          <span class="mb-1 block text-xs text-ink-dim">Energy max</span>
          <input
            type="number" min="0" max="1" step="0.05" value={energyMax ?? ''}
            oninput={(e) => { energyMax = num(e); markDirty() }}
            class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          />
        </label>
      </div>

      <div class="grid grid-cols-2 gap-3">
        <label class="block">
          <span class="mb-1 block text-xs text-ink-dim">BPM min</span>
          <input
            type="number" min="0" max="300" step="1" value={bpmMin ?? ''}
            oninput={(e) => { bpmMin = num(e); markDirty() }}
            class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          />
        </label>
        <label class="block">
          <span class="mb-1 block text-xs text-ink-dim">BPM max</span>
          <input
            type="number" min="0" max="300" step="1" value={bpmMax ?? ''}
            oninput={(e) => { bpmMax = num(e); markDirty() }}
            class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          />
        </label>
      </div>

      <label class="block sm:col-span-2">
        <span class="mb-1 block text-xs text-ink-dim">Playlist refresh</span>
        <select
          class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          value={String(refreshInterval)}
          onchange={(e) => {
            refreshInterval = Number((e.currentTarget as HTMLSelectElement).value)
            markDirty()
          }}
        >
          <option value="0">Manual only</option>
          <option value="60">Every hour</option>
          <option value="360">Every 6 hours</option>
          <option value="1440">Every day</option>
        </select>
      </label>

      <div class="sm:col-span-2">
        <span class="mb-1 block text-xs text-ink-dim">Seed artists</span>
        <div class="flex flex-wrap gap-1.5">
          {#each seedIds as id (id)}
            <span class="inline-flex items-center gap-1 rounded-full bg-accent/10 px-2 py-0.5 text-[11px] text-accent">
              {artistName(id)}
              <button
                type="button"
                onclick={() => removeArtist('seed', id)}
                class="rounded p-0.5 hover:bg-accent/20"
                aria-label="Remove seed artist {artistName(id)}"
              >✕</button>
            </span>
          {/each}
        </div>
        <input
          bind:value={seedQuery}
          placeholder="Add a seed artist…"
          class="mt-1.5 w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink placeholder:text-ink-faint focus:border-accent/60 focus:outline-none"
        />
        {#if seedQuery.trim()}
          <div class="mt-1 flex flex-wrap gap-1">
            {#each suggestions(seedQuery, seedIds) as artist (artist.id)}
              <button
                type="button"
                onclick={() => addArtist('seed', artist.id)}
                class="rounded border border-line px-2 py-0.5 text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent"
              >{artist.name}</button>
            {:else}
              <span class="text-[11px] text-ink-dim">No artist matches.</span>
            {/each}
          </div>
        {/if}
        <p class="mt-1 text-[11px] text-ink-dim">Seeds anchor the mix when it has no prompt.</p>
      </div>

      <div class="sm:col-span-2">
        <span class="mb-1 block text-xs text-ink-dim">Only these artists (optional)</span>
        <div class="flex flex-wrap gap-1.5">
          {#each includeIds as id (id)}
            <span class="inline-flex items-center gap-1 rounded-full border border-line px-2 py-0.5 text-[11px] text-ink-dim">
              {artistName(id)}
              <button
                type="button"
                onclick={() => removeArtist('include', id)}
                class="rounded p-0.5 hover:bg-surface-2"
                aria-label="Remove {artistName(id)} from the allow-list"
              >✕</button>
            </span>
          {/each}
        </div>
        <input
          bind:value={includeQuery}
          placeholder="Restrict the pool to an artist…"
          class="mt-1.5 w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink placeholder:text-ink-faint focus:border-accent/60 focus:outline-none"
        />
        {#if includeQuery.trim()}
          <div class="mt-1 flex flex-wrap gap-1">
            {#each suggestions(includeQuery, includeIds) as artist (artist.id)}
              <button
                type="button"
                onclick={() => addArtist('include', artist.id)}
                class="rounded border border-line px-2 py-0.5 text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent"
              >{artist.name}</button>
            {:else}
              <span class="text-[11px] text-ink-dim">No artist matches.</span>
            {/each}
          </div>
        {/if}
        <p class="mt-1 text-[11px] text-ink-dim">Limits generation to these artists and the seeds.</p>
      </div>
    </section>

    <TrackList tracks={steps.map((s) => s.track)} {steps} empty="This mix produced no tracks." />
  {/if}
</div>

{#if confirmingDelete && mix}
  <Modal title="Delete mix" onclose={() => (confirmingDelete = false)} size="sm">
    <p class="text-sm text-ink-dim">
      Delete “{mix.name}”? A published Subsonic playlist is removed too.
    </p>
    <div class="mt-4 flex justify-end gap-2">
      <button type="button" onclick={() => (confirmingDelete = false)} class="rounded-lg px-3 py-1.5 text-xs text-ink-dim">Cancel</button>
      <button
        type="button"
        onclick={destroy}
        disabled={busy}
        class="rounded-lg bg-red-600/80 px-3 py-1.5 text-xs font-medium text-white disabled:opacity-40"
      >Delete</button>
    </div>
  </Modal>
{/if}

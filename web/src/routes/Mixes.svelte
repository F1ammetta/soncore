<script lang="ts">
  import { api, type Mix } from '../lib/api'
  import { router } from '../lib/router.svelte'

  let mixes = $state<Mix[]>([])
  let loading = $state(true)
  let error = $state<string | null>(null)
  let name = $state('')
  let creating = $state(false)

  $effect(() => {
    void load()
  })

  async function load() {
    loading = true
    try {
      mixes = (await api.mixes()).mixes
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load mixes'
    } finally {
      loading = false
    }
  }

  async function create(e: SubmitEvent) {
    e.preventDefault()
    if (!name.trim()) return
    creating = true
    try {
      const { mix } = await api.createMix({ name: name.trim(), diversityFactor: 0.45 })
      router.go(`/mixes/${mix.id}`)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not create the mix'
    } finally {
      creating = false
    }
  }

  async function remove(mix: Mix) {
    if (!confirm(`Delete "${mix.name}"?`)) return
    try {
      await api.deleteMix(mix.id)
      mixes = mixes.filter((m) => m.id !== mix.id)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not delete the mix'
    }
  }
</script>

<div class="mx-auto max-w-4xl px-4 py-6 sm:px-6">
  <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 class="text-2xl font-semibold tracking-tight text-ink">Smart Mixes</h1>
      <p class="mt-1 text-sm text-ink-dim">Saved vibe definitions. Tracks are generated on open.</p>
    </div>
    <form onsubmit={create} class="flex gap-2">
      <input
        bind:value={name}
        placeholder="New mix name"
        class="w-44 rounded-lg border border-line bg-surface-1 px-3 py-1.5 text-xs text-ink outline-none placeholder:text-ink-faint focus:border-accent/60"
      />
      <button
        type="submit"
        disabled={creating || !name.trim()}
        class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0 disabled:opacity-40"
      >
        Create
      </button>
    </form>
  </header>

  {#if error}
    <p class="mb-3 text-xs text-red-400">{error}</p>
  {/if}

  {#if loading}
    <p class="py-10 text-center text-sm text-ink-faint">Loading…</p>
  {:else if mixes.length === 0}
    <div class="rounded-xl border border-dashed border-line px-6 py-12 text-center">
      <p class="text-sm text-ink-dim">No mixes yet.</p>
      <p class="mt-1 text-xs text-ink-faint">
        Build one from a prompt on the <button type="button" class="text-accent hover:underline" onclick={() => router.go('/')}>home page</button>,
        or create an empty mix above and tune it.
      </p>
    </div>
  {:else}
    <ul class="space-y-2">
      {#each mixes as mix (mix.id)}
        <li class="flex items-center gap-3 rounded-xl border border-line bg-surface-1/50 px-3 py-2.5">
          <button type="button" class="min-w-0 flex-1 text-left" onclick={() => router.go(`/mixes/${mix.id}`)}>
            <span class="block truncate text-sm text-ink">{mix.name}</span>
            <span class="block truncate text-[11px] text-ink-faint">
              {mix.promptText || 'no prompt'}
              · diversity {Math.round(mix.diversityFactor * 100)}%
              {#if mix.bpmMin || mix.bpmMax}
                · bpm {mix.bpmMin ?? '–'}–{mix.bpmMax ?? '–'}
              {/if}
            </span>
          </button>
          <button
            type="button"
            onclick={() => remove(mix)}
            class="rounded p-1.5 text-ink-faint hover:bg-surface-2 hover:text-red-400"
            title="Delete"
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
              <path d="M4 7h16M9 7V4h6v3m-8 0 1 13h8l1-13" />
            </svg>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

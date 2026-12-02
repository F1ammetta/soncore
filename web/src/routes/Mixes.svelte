<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { api, type Mix } from '../lib/api'
  import { router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Modal from '../components/Modal.svelte'
  import Skeleton from '../components/Skeleton.svelte'

  let mixes = $state<Mix[]>([])
  let loading = $state(true)
  let error = $state<string | null>(null)
  let creating = $state(false)
  let showCreate = $state(false)
  let name = $state('')
  let prompt = $state('')
  let confirmFor = $state<Mix | null>(null)

  onMount(() => {
    setPageTitle('Smart Mixes')
    void load()
  })

  async function load() {
    loading = true
    error = null
    try {
      mixes = (await api.mixes()).mixes
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load mixes'
    } finally {
      loading = false
    }
  }

  async function create() {
    if (!name.trim() || creating) return
    creating = true
    try {
      const { mix } = await api.createMix({
        name: name.trim(),
        promptText: prompt.trim() || undefined,
        diversityFactor: 0.45,
      })
      showCreate = false
      name = ''
      prompt = ''
      router.go(`/mixes/${mix.id}`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not create the mix')
    } finally {
      creating = false
    }
  }

  async function remove(mix: Mix) {
    try {
      await api.deleteMix(mix.id)
      mixes = mixes.filter((m) => m.id !== mix.id)
      confirmFor = null
      toast.success('Mix deleted')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not delete the mix')
    }
  }
</script>

<div class="mx-auto w-full max-w-4xl px-4 py-6 sm:px-6">
  <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 id="page-title" tabindex="-1" class="text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">Smart Mixes</h1>
      <p class="mt-1 text-sm text-ink-dim">Saved definitions. Tracks are regenerated on open and on a schedule.</p>
    </div>
    <button
      type="button"
      onclick={() => (showCreate = true)}
      class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0"
    >New mix</button>
  </header>

  {#if error}
    <div class="mb-3 flex items-center gap-3 rounded-lg border border-red-500/30 bg-red-950/20 px-3 py-2 text-xs text-red-200">
      <span class="flex-1">{error}</span>
      <button type="button" class="underline" onclick={() => void load()}>Retry</button>
    </div>
  {/if}

  {#if loading}
    <Skeleton rows={5} />
  {:else if mixes.length === 0}
    <div class="rounded-xl border border-dashed border-line px-6 py-12 text-center">
      <p class="text-sm text-ink-dim">No mixes yet.</p>
      <p class="mt-1 text-xs text-ink-dim">
        Build one from a prompt on the <a href="/" class="text-accent hover:underline">home page</a>, or create one here and tune it.
      </p>
    </div>
  {:else}
    <ul class="space-y-2">
      {#each mixes as mix (mix.id)}
        <li class="flex items-center gap-3 rounded-xl border border-line bg-surface-1/50 px-3 py-2.5 hover:border-accent/30">
          <a
            href="/mixes/{mix.id}"
            class="min-w-0 flex-1 rounded"
            onclick={(e) => {
              e.preventDefault()
              router.go(`/mixes/${mix.id}`)
            }}
          >
            <span class="block truncate text-sm text-ink">{mix.name}</span>
            <span class="block truncate text-[11px] text-ink-dim">
              {mix.promptText ? `“${mix.promptText}”` : 'no prompt'} · diversity {Math.round(mix.diversityFactor * 100)}%
              {#if mix.bpmMin || mix.bpmMax}· bpm {mix.bpmMin ?? '–'}–{mix.bpmMax ?? '–'}{/if}
            </span>
          </a>
          <button
            type="button"
            onclick={() => (confirmFor = mix)}
            class="rounded p-1.5 text-ink-dim hover:bg-surface-2 hover:text-red-300"
            aria-label="Delete {mix.name}"
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
              <path d="M4 7h16M9 7V4h6v3m-8 0 1 13h8l1-13" />
            </svg>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

{#if showCreate}
  <Modal title="New smart mix" onclose={() => (showCreate = false)} size="sm">
    <form
      onsubmit={(e) => {
        e.preventDefault()
        void create()
      }}
      class="space-y-3"
    >
      <label class="block">
        <span class="mb-1 block text-xs text-ink-dim">Name</span>
        <input
          bind:value={name}
          class="w-full rounded-lg border border-line bg-surface-2 px-3 py-2 text-sm text-ink focus:border-accent focus:outline-none"
        />
      </label>
      <label class="block">
        <span class="mb-1 block text-xs text-ink-dim">Prompt (optional)</span>
        <textarea
          bind:value={prompt}
          rows="2"
          placeholder="ethereal forest folk, late-night Cure…"
          class="w-full resize-y rounded-lg border border-line bg-surface-2 px-3 py-2 text-sm text-ink placeholder:text-ink-faint focus:border-accent focus:outline-none"
        ></textarea>
        <span class="mt-1 block text-[11px] text-ink-dim">
          A prompt makes the mix regenerate through the same hybrid retriever as the home page.
        </span>
      </label>
      <div class="flex justify-end gap-2">
        <button type="button" onclick={() => (showCreate = false)} class="rounded-lg px-3 py-1.5 text-xs text-ink-dim">Cancel</button>
        <button
          type="submit"
          disabled={creating || !name.trim()}
          class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0 disabled:opacity-40"
        >{creating ? 'Creating…' : 'Create'}</button>
      </div>
    </form>
  </Modal>
{/if}

{#if confirmFor}
  <Modal title="Delete mix" onclose={() => (confirmFor = null)} size="sm">
    <p class="text-sm text-ink-dim">
      Delete “{confirmFor.name}”? A published Subsonic playlist is removed too.
    </p>
    <div class="mt-4 flex justify-end gap-2">
      <button type="button" onclick={() => (confirmFor = null)} class="rounded-lg px-3 py-1.5 text-xs text-ink-dim">Cancel</button>
      <button
        type="button"
        onclick={() => confirmFor && remove(confirmFor)}
        class="rounded-lg bg-red-600/80 px-3 py-1.5 text-xs font-medium text-white"
      >Delete</button>
    </div>
  </Modal>
{/if}

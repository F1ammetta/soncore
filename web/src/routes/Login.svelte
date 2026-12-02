<script lang="ts">
  import { api } from '../lib/api'

  let { onlogin }: { onlogin: (user: { id: string; username: string; admin: boolean }) => void } = $props()

  let username = $state('')
  let password = $state('')
  let busy = $state(false)
  let error = $state<string | null>(null)

  async function submit(e: SubmitEvent) {
    e.preventDefault()
    busy = true
    error = null
    try {
      const res = await api.login(username.trim(), password)
      onlogin(res.user)
    } catch (err) {
      error = err instanceof Error ? err.message : 'sign in failed'
    } finally {
      busy = false
    }
  }
</script>

<main class="grid min-h-[100dvh] place-items-center px-4">
  <div class="w-full max-w-sm">
    <div class="mb-8 text-center">
      <div class="mx-auto mb-3 grid h-12 w-12 place-items-center rounded-xl bg-accent/15 text-accent">
        <svg viewBox="0 0 24 24" class="h-6 w-6" fill="currentColor"><path d="M12 2v9.5M8 5v6.5M16 5v6.5M12 13a3 3 0 1 0 0 6 3 3 0 0 0 0-6Z"/></svg>
      </div>
      <h1 id="page-title" tabindex="-1" class="text-lg font-medium text-ink outline-none">Sign in to Soncore</h1>
      <p class="mt-1 text-xs text-ink-faint">Use your music server account.</p>
    </div>

    <form onsubmit={submit} class="space-y-3 rounded-xl border border-line bg-surface-1/70 p-5">
      <label class="block">
        <span class="mb-1 block text-xs text-ink-dim">Username</span>
        <input
          bind:value={username}
          required
          autocomplete="username"
          class="w-full rounded-lg border border-line bg-surface-0 px-3 py-2 text-sm text-ink focus:border-accent focus:outline-none"
        />
      </label>
      <label class="block">
        <span class="mb-1 block text-xs text-ink-dim">Password</span>
        <input
          type="password"
          bind:value={password}
          required
          autocomplete="current-password"
          class="w-full rounded-lg border border-line bg-surface-0 px-3 py-2 text-sm text-ink focus:border-accent focus:outline-none"
        />
      </label>

      {#if error}
        <p class="text-xs text-red-300" role="alert">{error}</p>
      {/if}

      <button
        type="submit"
        disabled={busy}
        class="w-full rounded-lg bg-accent px-3 py-2 text-sm font-medium text-surface-0 transition-opacity hover:opacity-90 disabled:opacity-50"
      >
        {busy ? 'Signing in…' : 'Sign in'}
      </button>
    </form>
  </div>
</main>

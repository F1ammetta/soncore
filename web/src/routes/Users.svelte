<script lang="ts">
  import { setPageTitle } from '../lib/title.svelte'
  import { api, type User } from '../lib/api'

  let users = $state<User[]>([])
  let loading = $state(true)
  let error = $state<string | null>(null)
  let notice = $state<string | null>(null)

  let username = $state('')
  let password = $state('')
  let admin = $state(false)
  let creating = $state(false)
  let showPassword = $state(false)

  let resetFor = $state<string | null>(null)
  let resetPassword = $state('')
  let busy = $state<string | null>(null)

  $effect(() => {
    setPageTitle('Users')
    void load()
  })

  async function load() {
    loading = true
    try {
      users = (await api.users()).users
      error = null
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load users'
    } finally {
      loading = false
    }
  }

  function flash(message: string) {
    notice = message
    setTimeout(() => (notice = null), 4000)
  }

  // Unambiguous alphabet: no 0/O or 1/l/I to mistype into a client.
  function generatePassword(): string {
    const alphabet = 'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789'
    const bytes = crypto.getRandomValues(new Uint8Array(24))
    return Array.from(bytes, (b) => alphabet[b % alphabet.length]).join('')
  }

  async function create(e: SubmitEvent) {
    e.preventDefault()
    error = null
    creating = true
    try {
      const { user } = await api.createUser({
        username: username.trim(),
        password,
        admin,
      })
      users = [...users, user].sort((a, b) => a.username.localeCompare(b.username))
      flash(`Created ${user.username}`)
      username = ''
      password = ''
      admin = false
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not create the user'
    } finally {
      creating = false
    }
  }

  async function patch(user: User, input: { enabled?: boolean; admin?: boolean }) {
    busy = user.id
    error = null
    try {
      const { user: updated } = await api.updateUser(user.id, input)
      users = users.map((u) => (u.id === updated.id ? updated : u))
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not update the user'
    } finally {
      busy = null
    }
  }

  async function reset(user: User) {
    if (resetFor !== user.id) {
      resetFor = user.id
      resetPassword = generatePassword()
      return
    }
    if (resetPassword.length < 8) {
      error = 'password must be at least 8 characters'
      return
    }
    busy = user.id
    try {
      await api.updateUser(user.id, { password: resetPassword })
      flash(`Password reset for ${user.username} — copy it now`)
      resetFor = null
      resetPassword = ''
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not reset the password'
    } finally {
      busy = null
    }
  }

  async function remove(user: User) {
    if (!confirm(`Delete ${user.username}? Their playlists, mixes and history go with them.`)) return
    busy = user.id
    try {
      await api.deleteUser(user.id)
      users = users.filter((u) => u.id !== user.id)
      flash(`Deleted ${user.username}`)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not delete the user'
    } finally {
      busy = null
    }
  }
</script>

<div class="mx-auto max-w-3xl px-4 py-6 sm:px-6">
  <header class="mb-5">
    <h1 class="text-2xl font-semibold tracking-tight text-ink">Users</h1>
    <p class="mt-1 text-sm text-ink-dim">
      Accounts for the web app and Subsonic clients. Each one gets its own listening
      history, recommendations and plays.
    </p>
  </header>

  {#if error}
    <p class="mb-3 rounded-lg border border-red-400/30 bg-red-400/10 px-3 py-2 text-xs text-red-300">{error}</p>
  {/if}
  {#if notice}
    <p class="mb-3 rounded-lg border border-accent/30 bg-accent/10 px-3 py-2 text-xs text-accent">{notice}</p>
  {/if}

  <form
    onsubmit={create}
    class="mb-6 rounded-xl border border-line bg-surface-1/50 p-4"
  >
    <h2 class="mb-3 text-sm font-medium text-ink">New user</h2>
    <div class="flex flex-wrap items-end gap-2">
      <label class="min-w-36 flex-1">
        <span class="mb-1 block text-[11px] uppercase tracking-wider text-ink-faint">Username</span>
        <input
          bind:value={username}
          autocomplete="off"
          placeholder="e.g. test"
          class="w-full rounded-lg border border-line bg-surface-0 px-3 py-2 text-sm text-ink outline-none focus:border-accent/60"
        />
      </label>
      <label class="min-w-44 flex-1">
        <span class="mb-1 block text-[11px] uppercase tracking-wider text-ink-faint">Password</span>
        <div class="flex gap-1.5">
          <input
            bind:value={password}
            type={showPassword ? 'text' : 'password'}
            autocomplete="new-password"
            placeholder="min 8 characters"
            class="w-full rounded-lg border border-line bg-surface-0 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-accent/60"
          />
          <button
            type="button"
            onclick={() => {
              password = generatePassword()
              showPassword = true
            }}
            class="shrink-0 rounded-lg border border-line px-2 text-[11px] text-ink-dim hover:bg-surface-2 hover:text-ink"
            title="Generate a password"
          >Generate</button>
        </div>
      </label>
      <label class="flex h-9 items-center gap-2 rounded-lg border border-line px-3 text-xs text-ink-dim">
        <input type="checkbox" bind:checked={admin} class="accent-accent" />
        Admin
      </label>
      <button
        type="submit"
        disabled={creating || !username.trim() || password.length < 8}
        class="h-9 rounded-lg bg-accent px-4 text-xs font-medium text-surface-0 disabled:opacity-40"
      >{creating ? 'Creating…' : 'Create user'}</button>
    </div>
  </form>

  {#if loading}
    <p class="py-10 text-center text-sm text-ink-faint">Loading…</p>
  {:else}
    <ul class="space-y-2">
      {#each users as user (user.id)}
        <li class="rounded-xl border border-line bg-surface-1/50 px-3 py-2.5">
          <div class="flex flex-wrap items-center gap-2">
            <span class="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-surface-2 text-[11px] font-medium uppercase text-ink-dim">
              {user.username.slice(0, 2)}
            </span>
            <span class="min-w-0 flex-1">
              <span class="flex items-center gap-1.5">
                <span class="truncate text-sm text-ink">{user.username}</span>
                {#if user.admin}
                  <span class="rounded bg-accent/15 px-1.5 py-0.5 text-[10px] uppercase tracking-wide text-accent">admin</span>
                {/if}
                {#if !user.enabled}
                  <span class="rounded bg-red-400/15 px-1.5 py-0.5 text-[10px] uppercase tracking-wide text-red-300">disabled</span>
                {/if}
              </span>
              <span class="block text-[11px] text-ink-faint">
                joined {new Date(user.createdAt * 1000).toLocaleDateString()}
              </span>
            </span>

            <div class="flex flex-wrap items-center gap-1">
              <button
                type="button"
                disabled={busy === user.id}
                onclick={() => patch(user, { enabled: !user.enabled })}
                class="rounded-lg border border-line px-2 py-1 text-[11px] text-ink-dim hover:bg-surface-2 hover:text-ink disabled:opacity-40"
              >{user.enabled ? 'Disable' : 'Enable'}</button>
              <button
                type="button"
                disabled={busy === user.id}
                onclick={() => patch(user, { admin: !user.admin })}
                class="rounded-lg border border-line px-2 py-1 text-[11px] text-ink-dim hover:bg-surface-2 hover:text-ink disabled:opacity-40"
              >{user.admin ? 'Remove admin' : 'Make admin'}</button>
              <button
                type="button"
                disabled={busy === user.id}
                onclick={() => reset(user)}
                class="rounded-lg border border-line px-2 py-1 text-[11px] text-ink-dim hover:bg-surface-2 hover:text-ink disabled:opacity-40"
              >{resetFor === user.id ? 'Set password' : 'Reset password'}</button>
              <button
                type="button"
                disabled={busy === user.id}
                onclick={() => remove(user)}
                class="rounded-lg border border-line px-2 py-1 text-[11px] text-ink-faint hover:bg-surface-2 hover:text-red-400 disabled:opacity-40"
              >Delete</button>
            </div>
          </div>

          {#if resetFor === user.id}
            <div class="mt-2 flex items-center gap-2 border-t border-line/60 pt-2">
              <input
                bind:value={resetPassword}
                class="min-w-0 flex-1 rounded-lg border border-line bg-surface-0 px-2 py-1.5 font-mono text-xs text-ink outline-none focus:border-accent/60"
              />
              <button
                type="button"
                onclick={() => {
                  void navigator.clipboard?.writeText(resetPassword)
                  flash('Password copied')
                }}
                class="rounded-lg border border-line px-2 py-1.5 text-[11px] text-ink-dim hover:bg-surface-2 hover:text-ink"
              >Copy</button>
              <button
                type="button"
                onclick={() => {
                  resetFor = null
                  resetPassword = ''
                }}
                class="px-1 text-[11px] text-ink-faint hover:text-ink"
              >Cancel</button>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
    <p class="mt-4 text-[11px] text-ink-faint">
      Adding a user here is enough for Symfonium: sign in with the same username and
      password, then switch accounts to give it its own recommendations.
    </p>
  {/if}
</div>

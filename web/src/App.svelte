<script lang="ts">
  import { onMount } from 'svelte'
  import { api, onUnauthorised } from './lib/api'
  import { player } from './lib/player.svelte'
  import { match, router } from './lib/router.svelte'
  import QueueDrawer from './components/QueueDrawer.svelte'
  import Sidebar from './components/Sidebar.svelte'
  import PlayerDock from './components/PlayerDock.svelte'
  import Login from './routes/Login.svelte'
  import Home from './routes/Home.svelte'
  import Library from './routes/Library.svelte'
  import Mixes from './routes/Mixes.svelte'
  import MixDetail from './routes/MixDetail.svelte'
  import NowPlaying from './routes/NowPlaying.svelte'
  import Stats from './routes/Stats.svelte'
  import Users from './routes/Users.svelte'
  import Connections from './routes/Connections.svelte'

  type User = { id: string; username: string; admin: boolean }
  type Route =
    | { name: 'home' }
    | { name: 'library' }
    | { name: 'mixes' }
    | { name: 'mix'; id: string }
    | { name: 'now-playing' }
    | { name: 'stats' }
    | { name: 'users' }
    | { name: 'connections' }
    | { name: 'notfound' }

  let user = $state<User | null>(null)
  let ready = $state(false)

  const route = $derived(resolve(router.path))

  function resolve(path: string): Route {
    const mix = match('/mixes/:id', path)
    if (mix) return { name: 'mix', id: mix.id }
    switch (path.replace(/\/+$/, '') || '/') {
      case '/':
        return { name: 'home' }
      case '/library':
        return { name: 'library' }
      case '/mixes':
        return { name: 'mixes' }
      case '/now-playing':
        return { name: 'now-playing' }
      case '/stats':
        return { name: 'stats' }
      case '/users':
        return { name: 'users' }
      case '/connections':
        return { name: 'connections' }
      default:
        return { name: 'notfound' }
    }
  }

  onMount(() => {
    player.restore()

    void (async () => {
      try {
        user = (await api.me()).user
      } catch {
        user = null
      } finally {
        ready = true
      }
    })()

    return onUnauthorised(() => {
      user = null
    })
  })

  async function logout() {
    try {
      await api.logout()
    } catch {
      /* ignore */
    }
    user = null
    router.go('/')
  }

  // Global keyboard transport, ignored while typing.
  function onKey(e: KeyboardEvent) {
    const target = e.target as HTMLElement | null
    if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return
    if (e.code === 'Space') {
      e.preventDefault()
      player.toggle()
    } else if (e.code === 'ArrowRight' && e.shiftKey) player.seek(player.position + 30)
    else if (e.code === 'ArrowLeft' && e.shiftKey) player.seek(player.position - 30)
    else if (e.code === 'KeyM') player.setMuted(!player.muted)
  }
</script>

<svelte:window onkeydown={onKey} />

{#if !ready}
  <div class="grid min-h-screen place-items-center">
    <span class="text-sm text-ink-faint">Loading Soncore…</span>
  </div>
{:else if !user}
  <Login onlogin={(u) => (user = u)} />
{:else if route.name === 'now-playing'}
  <NowPlaying />
{:else}
  <div class="flex h-screen overflow-hidden">
    <Sidebar username={user.username} admin={user.admin} onlogout={logout} />

    <div class="flex min-w-0 flex-1 flex-col">
      <main class="min-h-0 flex-1 overflow-y-auto">
        {#if route.name === 'home'}
          <Home />
        {:else if route.name === 'library'}
          <Library />
        {:else if route.name === 'mixes'}
          <Mixes />
        {:else if route.name === 'mix'}
          {#key route.id}
            <MixDetail id={route.id} />
          {/key}
        {:else if route.name === 'stats'}
          <Stats />
        {:else if route.name === 'users' && user.admin}
          <Users />
        {:else if route.name === 'connections'}
          <Connections />
        {:else}
          <div class="grid min-h-[60vh] place-items-center">
            <div class="text-center">
              <p class="text-sm text-ink-dim">That page does not exist.</p>
              <button type="button" onclick={() => router.go('/')} class="mt-2 text-xs text-accent hover:underline">
                Back to Vibe Home
              </button>
            </div>
          </div>
        {/if}
      </main>

      <PlayerDock />
    </div>
  </div>
  <QueueDrawer />
{/if}

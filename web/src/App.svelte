<script lang="ts">
  import { onMount } from 'svelte'
  import { api, onUnauthorised } from './lib/api'
  import { player } from './lib/player.svelte'
  import { match, router } from './lib/router.svelte'
  import { setPageTitle, pageTitle } from './lib/title.svelte'
  import { toast } from './lib/toast.svelte'
  import MobileNav from './components/MobileNav.svelte'
  import PlayerDock from './components/PlayerDock.svelte'
  import QueueDrawer from './components/QueueDrawer.svelte'
  import SearchModal from './components/SearchModal.svelte'
  import Sidebar from './components/Sidebar.svelte'
  import Toaster from './components/Toaster.svelte'
  import Album from './routes/Album.svelte'
  import Artist from './routes/Artist.svelte'
  import Explore from './routes/Explore.svelte'
  import Connections from './routes/Connections.svelte'
  import Home from './routes/Home.svelte'
  import Library from './routes/Library.svelte'
  import Login from './routes/Login.svelte'
  import MixDetail from './routes/MixDetail.svelte'
  import Mixes from './routes/Mixes.svelte'
  import NowPlaying from './routes/NowPlaying.svelte'
  import Playlist from './routes/Playlist.svelte'
  import Playlists from './routes/Playlists.svelte'
  import Search from './routes/Search.svelte'
  import Settings from './routes/Settings.svelte'
  import Stats from './routes/Stats.svelte'
  import Track from './routes/Track.svelte'
  import Users from './routes/Users.svelte'

  type User = { id: string; username: string; admin: boolean }
  type Route =
    | { name: 'home' }
    | { name: 'library' }
    | { name: 'search' }
    | { name: 'explore' }
    | { name: 'album'; id: string }
    | { name: 'artist'; id: string }
    | { name: 'track'; id: string }
    | { name: 'playlists' }
    | { name: 'playlist'; id: string }
    | { name: 'mixes' }
    | { name: 'mix'; id: string }
    | { name: 'now-playing' }
    | { name: 'stats' }
    | { name: 'settings' }
    | { name: 'users' }
    | { name: 'connections' }
    | { name: 'notfound' }

  let user = $state<User | null>(null)
  let ready = $state(false)
  let searchOpen = $state(false)
  let main = $state<HTMLElement | null>(null)

  const route = $derived(resolve(router.path))

  function resolve(path: string): Route {
    for (const [pattern, name] of [
      ['/albums/:id', 'album'],
      ['/artists/:id', 'artist'],
      ['/tracks/:id', 'track'],
      ['/playlists/:id', 'playlist'],
      ['/mixes/:id', 'mix'],
    ] as const) {
      const params = match(pattern, path)
      if (params) return { name, id: params.id } as Route
    }
    switch (path.replace(/\/+$/, '') || '/') {
      case '/':
        return { name: 'home' }
      case '/library':
        return { name: 'library' }
      case '/search':
        return { name: 'search' }
      case '/explore':
        return { name: 'explore' }
      case '/playlists':
        return { name: 'playlists' }
      case '/mixes':
        return { name: 'mixes' }
      case '/now-playing':
        return { name: 'now-playing' }
      case '/stats':
        return { name: 'stats' }
      case '/settings':
        return { name: 'settings' }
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
    syncViewport()

    // Browsers disagree about dvh (and some tablet browsers ignore it), which
    // collapsed the shell and pushed the dock to the end of the page. A pixel
    // height from the live window is unambiguous.
    window.addEventListener('resize', syncViewport)
    window.addEventListener('orientationchange', syncViewport)
    window.visualViewport?.addEventListener('resize', syncViewport)

    const stopViewport = () => {
      window.removeEventListener('resize', syncViewport)
      window.removeEventListener('orientationchange', syncViewport)
      window.visualViewport?.removeEventListener('resize', syncViewport)
    }

    void (async () => {
      try {
        user = (await api.me()).user
      } catch {
        user = null
      } finally {
        ready = true
      }
    })()

    const stopAuth = onUnauthorised(() => {
      if (!user) return
      user = null
      player.reset()
      setPageTitle('Sign in')
      toast.error('Your session ended. Sign in again.')
    })

    return () => {
      stopAuth()
      stopViewport()
    }
  })

  function syncViewport() {
    document.documentElement.style.setProperty('--app-height', `${window.innerHeight}px`)
  }

  // The scroll container is <main>, not the window; move focus to the page
  // heading after each navigation so keyboard and screen-reader users land on
  // the new content instead of a removed element.
  $effect(() => {
    // Re-run on every navigation.
    const path = router.path
    const search = router.search
    if (route.name === 'notfound') setPageTitle('Page not found')
    main?.scrollTo({ top: 0 })

    // Detail pages render their heading after their data arrives, so focus
    // the page title when it appears instead of racing the fetch.
    let cancelled = false
    let timer: ReturnType<typeof setTimeout> | null = null
    let attempts = 0
    const focusTitle = () => {
      if (cancelled) return
      const heading = document.getElementById('page-title')
      if (heading) {
        heading.focus({ preventScroll: true })
        return
      }
      if (attempts++ < 40) timer = setTimeout(focusTitle, 50)
    }
    const raf = requestAnimationFrame(focusTitle)
    void path
    void search

    return () => {
      cancelled = true
      cancelAnimationFrame(raf)
      if (timer) clearTimeout(timer)
    }
  })

  $effect(() => {
    document.title = pageTitle.value ? `${pageTitle.value} · Soncore` : 'Soncore'
  })

  async function logout() {
    try {
      await api.logout()
    } catch {
      /* ignore */
    }
    player.reset()
    user = null
    router.go('/')
  }

  function onKey(e: KeyboardEvent) {
    const target = e.target as HTMLElement | null
    const typing =
      target?.closest('input, textarea, select, [contenteditable="true"], [role="textbox"]') != null

    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault()
      searchOpen = !searchOpen
      return
    }
    if (e.key === '/' && !typing && !searchOpen) {
      e.preventDefault()
      // The prompt is the primary input on Home; everywhere else "/" is search.
      const prompt = document.getElementById('vibe-prompt')
      if (route.name === 'home' && prompt) {
        prompt.focus()
        return
      }
      searchOpen = true
      return
    }
    if (searchOpen) return

    // Never steal Space/letters from a focused button, link or menu: those
    // keys activate the control the user is on.
    const onControl = target?.closest('button, a, [role="menuitem"], [role="option"]') != null
    if (typing || onControl || e.repeat) return

    if (e.code === 'Space') {
      e.preventDefault()
      player.toggle()
    } else if (e.key === 'ArrowRight') {
      e.preventDefault()
      player.seek(player.position + (e.shiftKey ? 30 : 5))
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault()
      player.seek(player.position - (e.shiftKey ? 30 : 5))
    } else if (e.key === 'm') {
      player.setMuted(!player.muted)
    } else if (e.key === 's') {
      player.toggleShuffle()
    }
  }
</script>

<svelte:window onkeydown={onKey} />

{#if !ready}
  <div class="app-fill grid place-items-center">
    <span class="text-sm text-ink-dim">Loading Soncore…</span>
  </div>
{:else if !user}
  <Login onlogin={(u) => (user = u)} />
{:else if route.name === 'now-playing'}
  <NowPlaying />
  {#if searchOpen}
    <SearchModal onclose={() => (searchOpen = false)} />
  {/if}
  <QueueDrawer />
  <Toaster />
{:else}
  <a class="skip-link" href="#main">Skip to content</a>
  <div class="app-shell flex">
    <div class="hidden md:flex">
      <Sidebar username={user.username} admin={user.admin} onlogout={logout} />
    </div>

    <div class="flex min-w-0 flex-1 flex-col">
      <main id="main" bind:this={main} class="min-h-0 flex-1 overflow-y-auto overscroll-contain">
        {#if route.name === 'home'}
          <Home />
        {:else if route.name === 'library'}
          <Library />
        {:else if route.name === 'search'}
          <Search />
        {:else if route.name === 'explore'}
          <Explore />
        {:else if route.name === 'album'}
          {#key route.id}<Album id={route.id} />{/key}
        {:else if route.name === 'artist'}
          {#key route.id}<Artist id={route.id} />{/key}
        {:else if route.name === 'track'}
          {#key route.id}<Track id={route.id} />{/key}
        {:else if route.name === 'playlists'}
          <Playlists />
        {:else if route.name === 'playlist'}
          {#key route.id}<Playlist id={route.id} />{/key}
        {:else if route.name === 'mixes'}
          <Mixes />
        {:else if route.name === 'mix'}
          {#key route.id}<MixDetail id={route.id} />{/key}
        {:else if route.name === 'stats'}
          <Stats />
        {:else if route.name === 'settings'}
          <Settings username={user.username} onlogout={logout} />
        {:else if route.name === 'users' && user.admin}
          <Users />
        {:else if route.name === 'connections' && user.admin}
          <Connections />
        {:else}
          <div class="grid min-h-[60vh] place-items-center px-4">
            <div class="text-center">
              <h1 id="page-title" tabindex="-1" class="text-lg font-medium text-ink outline-none">Page not found</h1>
              <p class="mt-1 text-sm text-ink-dim">That address does not exist in this app.</p>
              <a href="/" class="mt-3 inline-block rounded-lg bg-accent/15 px-3 py-1.5 text-xs text-accent hover:bg-accent/25">
                Back to Vibe Home
              </a>
            </div>
          </div>
        {/if}
      </main>

      <div class="sr-only" aria-live="polite">
        {player.current ? `Now playing ${player.current.title} by ${player.current.artist ?? 'unknown artist'}` : ''}
      </div>
      <PlayerDock />
      <MobileNav admin={user.admin} />
    </div>
  </div>
  <QueueDrawer />
  {#if searchOpen}
    <SearchModal onclose={() => (searchOpen = false)} />
  {/if}
  <Toaster />
{/if}

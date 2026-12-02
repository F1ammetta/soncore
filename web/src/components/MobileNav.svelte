<script lang="ts">
  import { followLink, router } from '../lib/router.svelte'

  let { admin = false }: { admin?: boolean } = $props()
  let moreOpen = $state(false)

  const items = [
    { to: '/', label: 'Home', icon: 'M3 10.5 12 3l9 7.5V21H3z' },
    { to: '/library', label: 'Library', icon: 'M4 4h16v4H4zM4 10h16v4H4zM4 16h10v4H4z' },
    { to: '/search', label: 'Search', icon: 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm10 2-4.5-4.5' },
    { to: '/explore', label: 'Map', icon: 'M9 4 3 6v14l6-2 6 2 6-2V4l-6 2-6-2Zm0 0v14m6-12v14' },
    { to: '/playlists', label: 'Playlists', icon: 'M4 6h16M4 12h10M4 18h7M17 14v7M17 14l4-1v6' },
  ]

  const more = $derived.by(() => [
    { to: '/mixes', label: 'Smart Mixes', icon: 'M4 18h4V8H4zm6 0h4V4h-4zm6 0h4v-7h-4z' },
    { to: '/now-playing', label: 'Now Playing', icon: 'M9 18V6l10-2v12M9 18a3 3 0 1 1-3-3 3 3 0 0 1 3 3Zm10-2a3 3 0 1 1-3-3 3 3 0 0 1 3 3Z' },
    { to: '/stats', label: 'Telemetry', icon: 'M4 20V10m5 10V4m5 16v-7m5 7V7' },
    { to: '/settings', label: 'Settings', icon: 'M12 15.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7Zm8-3.5a8 8 0 0 0-.1-1.3l2-1.5-2-3.4-2.3.9a8 8 0 0 0-2.2-1.3L14.8 2h-4l-.6 2.4a8 8 0 0 0-2.2 1.3L5.7 4.8l-2 3.4 2 1.5a8 8 0 0 0 0 2.6l-2 1.5 2 3.4 2.3-.9a8 8 0 0 0 2.2 1.3l.6 2.4h4l.6-2.4a8 8 0 0 0 2.2-1.3l2.3.9 2-3.4-2-1.5c.1-.4.1-.9.1-1.3Z' },
    ...(admin
      ? [
          { to: '/users', label: 'Users', icon: 'M16 19v-1a4 4 0 0 0-4-4H7a4 4 0 0 0-4 4v1M9.5 10a3 3 0 1 0 0-6 3 3 0 0 0 0 6Zm7.5 9v-1a4 4 0 0 0-3-3.9M15 4.1a3 3 0 0 1 0 5.8' },
          { to: '/connections', label: 'Connections', icon: 'M10 13a5 5 0 0 0 7 0l2-2a5 5 0 0 0-7-7l-1 1M14 11a5 5 0 0 0-7 0l-2 2a5 5 0 0 0 7 7l1-1' },
        ]
      : []),
  ])

  const isActive = (to: string) =>
    to === '/' ? router.path === '/' : router.path === to || router.path.startsWith(to + '/')

  const moreActive = $derived(more.some((item) => isActive(item.to)))

  function go(event: MouseEvent, to: string) {
    moreOpen = false
    followLink(event, to)
  }
</script>

<svelte:window
  onkeydown={(event) => {
    if (event.key === 'Escape') moreOpen = false
  }}
/>

<div class="relative shrink-0 md:hidden">
  {#if moreOpen}
    <button
      type="button"
      class="fixed inset-0 z-40 bg-black/45"
      aria-label="Close menu"
      onclick={() => (moreOpen = false)}
    ></button>
    <div
      class="absolute bottom-full inset-x-2 z-50 mb-2 overflow-hidden rounded-xl border border-line bg-surface-1 shadow-2xl"
      id="mobile-more-menu"
      role="menu"
      aria-label="More sections"
    >
      <div class="max-h-[60vh] overflow-y-auto p-1.5">
        {#each more as item (item.to)}
          {@const active = isActive(item.to)}
          <a
            href={item.to}
            onclick={(e) => go(e, item.to)}
            role="menuitem"
            class="flex items-center gap-3 rounded-lg px-3 py-2 text-sm
              {active ? 'bg-accent/10 text-accent' : 'text-ink-dim hover:bg-surface-2 hover:text-ink'}"
            aria-current={active ? 'page' : undefined}
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4 shrink-0" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
              <path d={item.icon} />
            </svg>
            {item.label}
          </a>
        {/each}
      </div>
    </div>
  {/if}

  <nav
    class="flex items-stretch justify-around border-t border-line bg-surface-1/95 pb-[env(safe-area-inset-bottom)]"
    aria-label="Main"
  >
    {#each items as item (item.to)}
      {@const active = isActive(item.to)}
      <a
        href={item.to}
        onclick={(e) => go(e, item.to)}
        class="flex min-h-11 flex-1 flex-col items-center justify-center gap-0.5 py-1.5 text-[10px]
          {active ? 'text-accent' : 'text-ink-dim'}"
        aria-current={active ? 'page' : undefined}
      >
        <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
          <path d={item.icon} />
        </svg>
        {item.label}
      </a>
    {/each}

    <button
      type="button"
      onclick={() => (moreOpen = !moreOpen)}
      class="flex min-h-11 flex-1 flex-col items-center justify-center gap-0.5 py-1.5 text-[10px]
        {moreActive || moreOpen ? 'text-accent' : 'text-ink-dim'}"
      aria-haspopup="true"
      aria-expanded={moreOpen}
      aria-controls="mobile-more-menu"
    >
      <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
        <path d="M4 6h16M4 12h16M4 18h16" />
      </svg>
      More
    </button>
  </nav>
</div>

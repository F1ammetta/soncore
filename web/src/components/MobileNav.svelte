<script lang="ts">
  import { followLink, router } from '../lib/router.svelte'

  const items = [
    { to: '/', label: 'Home', icon: 'M3 10.5 12 3l9 7.5V21H3z' },
    { to: '/library', label: 'Library', icon: 'M4 4h16v4H4zM4 10h16v4H4zM4 16h10v4H4z' },
    { to: '/search', label: 'Search', icon: 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm10 2-4.5-4.5' },
    { to: '/explore', label: 'Map', icon: 'M9 4 3 6v14l6-2 6 2 6-2V4l-6 2-6-2Zm0 0v14m6-12v14' },
    { to: '/playlists', label: 'Playlists', icon: 'M4 6h16M4 12h10M4 18h7M17 14v7M17 14l4-1v6' },
    { to: '/settings', label: 'Settings', icon: 'M12 15.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7Z' },
  ]

  const isActive = (to: string) =>
    to === '/' ? router.path === '/' : router.path === to || router.path.startsWith(to + '/')
</script>

<nav
  class="flex shrink-0 items-stretch justify-around border-t border-line bg-surface-1/95 pb-[env(safe-area-inset-bottom)] lg:hidden"
  aria-label="Main"
>
  {#each items as item (item.to)}
    {@const active = isActive(item.to)}
    <a
      href={item.to}
      onclick={(e) => followLink(e, item.to)}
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
</nav>

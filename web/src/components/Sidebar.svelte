<script lang="ts">
  import { router } from '../lib/router.svelte'

  let { username, admin, onlogout }: { username: string; admin: boolean; onlogout: () => void } = $props()

  const items = [
    { to: '/', label: 'Vibe Home', icon: 'M3 10.5 12 3l9 7.5V21H3z' },
    { to: '/library', label: 'Library', icon: 'M4 4h16v4H4zM4 10h16v4H4zM4 16h10v4H4z' },
    { to: '/mixes', label: 'Smart Mixes', icon: 'M4 18h4V8H4zm6 0h4V4h-4zm6 0h4v-7h-4z' },
    { to: '/now-playing', label: 'Now Playing', icon: 'M9 18V6l10-2v12M9 18a3 3 0 1 1-3-3 3 3 0 0 1 3 3Zm10-2a3 3 0 1 1-3-3 3 3 0 0 1 3 3Z' },
    { to: '/stats', label: 'Telemetry', icon: 'M4 20V10m5 10V4m5 16v-7m5 7V7' },
    { to: '/connections', label: 'Connections', icon: 'M10 13a5 5 0 0 0 7 0l2-2a5 5 0 0 0-7-7l-1 1M14 11a5 5 0 0 0-7 0l-2 2a5 5 0 0 0 7 7l1-1' },
    { to: '/users', label: 'Users', adminOnly: true, icon: 'M16 19v-1a4 4 0 0 0-4-4H7a4 4 0 0 0-4 4v1M9.5 10a3 3 0 1 0 0-6 3 3 0 0 0 0 6Zm7.5 9v-1a4 4 0 0 0-3-3.9M15 4.1a3 3 0 0 1 0 5.8' },
  ]

  const visible = $derived(items.filter((item) => !item.adminOnly || admin))
</script>

<aside class="flex h-full w-14 shrink-0 flex-col border-r border-line bg-surface-1/70 lg:w-56">
  <div class="flex h-14 items-center gap-2 px-3 lg:px-4">
    <span class="grid h-7 w-7 place-items-center rounded-md bg-accent/15 text-accent">
      <svg viewBox="0 0 24 24" class="h-4 w-4" fill="currentColor"><path d="M12 2v9.5M8 5v6.5M16 5v6.5M12 13a3 3 0 1 0 0 6 3 3 0 0 0 0-6Z"/></svg>
    </span>
    <span class="hidden text-sm font-medium tracking-tight text-ink lg:block">Soncore</span>
  </div>

  <nav class="mt-2 flex flex-1 flex-col gap-0.5 px-2">
    {#each visible as item (item.to)}
      {@const active = router.path === item.to}
      <a
        href={item.to}
        onclick={(e) => {
          e.preventDefault()
          router.go(item.to)
        }}
        class="flex items-center gap-3 rounded-lg px-2.5 py-2 text-sm transition-colors
          {active ? 'bg-accent/10 text-accent' : 'text-ink-dim hover:bg-surface-2 hover:text-ink'}"
        title={item.label}
      >
        <svg viewBox="0 0 24 24" class="h-4 w-4 shrink-0" fill="none" stroke="currentColor" stroke-width="1.6">
          <path d={item.icon} />
        </svg>
        <span class="hidden lg:block">{item.label}</span>
      </a>
    {/each}
  </nav>

  <div class="border-t border-line/70 p-2">
    <div class="hidden items-center justify-between px-1.5 py-1 lg:flex">
      <span class="truncate text-xs text-ink-faint">{username}</span>
      <button
        type="button"
        onclick={onlogout}
        class="rounded px-1.5 py-1 text-xs text-ink-faint hover:bg-surface-2 hover:text-ink"
        title="Sign out"
      >Sign out</button>
    </div>
    <button
      type="button"
      onclick={onlogout}
      class="mx-auto grid h-8 w-8 place-items-center rounded text-ink-faint hover:bg-surface-2 hover:text-ink lg:hidden"
      title="Sign out"
    >
      <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
        <path d="M15 12H4m0 0 3-3m-3 3 3 3m5-9h6v12h-6" />
      </svg>
    </button>
  </div>
</aside>

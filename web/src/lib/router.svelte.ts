/**
 * Router: history API, query strings, and a navigation hook for the shell.
 *
 * The app renders every page inside a scrollable <main>, so the router cannot
 * scroll the window; App.svelte subscribes to `navigate` and resets the real
 * scroll container, moves focus and sets the document title.
 */

type NavListener = (path: string) => void

class Router {
  path = $state(typeof location === 'undefined' ? '/' : location.pathname)
  search = $state(typeof location === 'undefined' ? '' : location.search)

  private listeners = new Set<NavListener>()

  constructor() {
    if (typeof window !== 'undefined') {
      window.addEventListener('popstate', () => {
        this.path = location.pathname
        this.search = location.search
        this.emit()
      })
    }
  }

  /** Subscribe to navigations; returns the unsubscribe function. */
  onNavigate(fn: NavListener): () => void {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }

  get query(): URLSearchParams {
    return new URLSearchParams(this.search)
  }

  /** Current path with the query string, for links and redirects. */
  get href(): string {
    return this.path + this.search
  }

  go(to: string, replace = false): void {
    const url = new URL(to, location.origin)
    const next = url.pathname + url.search
    if (next === this.path + this.search) return
    if (replace) history.replaceState({}, '', next)
    else history.pushState({}, '', next)
    this.path = url.pathname
    this.search = url.search
    this.emit()
  }

  back(fallback = '/'): void {
    if (history.length > 1) history.back()
    else this.go(fallback)
  }

  private emit(): void {
    for (const fn of this.listeners) fn(this.path)
  }
}

export const router = new Router()

/** Matches "/albums/:id" against a path; returns params or null. */
export function match(pattern: string, path: string): Record<string, string> | null {
  const p = pattern.split('/').filter(Boolean)
  const a = path.split('/').filter(Boolean)
  if (p.length !== a.length) return null
  const params: Record<string, string> = {}
  for (let i = 0; i < p.length; i++) {
    if (p[i].startsWith(':')) params[p[i].slice(1)] = decodeURIComponent(a[i])
    else if (p[i] !== a[i]) return null
  }
  return params
}

/**
 * Click handler for an internal link. Returns true when the router handled it,
 * so middle-click, ⌘/Ctrl-click and target="_blank" keep working natively.
 */
export function followLink(e: MouseEvent, to: string, replace = false): boolean {
  if (e.defaultPrevented) return false
  if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return false
  e.preventDefault()
  router.go(to, replace)
  return true
}

/** Programmatic navigation for commands (not for anchors). */
export function navigate(to: string, replace = false): void {
  router.go(to, replace)
}

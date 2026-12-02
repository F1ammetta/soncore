/**
 * Minimal history-API router: enough for seven routes without a dependency.
 */
class Router {
  path = $state(typeof location === 'undefined' ? '/' : location.pathname)

  constructor() {
    if (typeof window !== 'undefined') {
      window.addEventListener('popstate', () => {
        this.path = location.pathname
      })
    }
  }

  go(to: string, replace = false): void {
    if (to === this.path) return
    if (replace) history.replaceState({}, '', to)
    else history.pushState({}, '', to)
    this.path = to
    window.scrollTo({ top: 0 })
  }
}

export const router = new Router()

/** Matches "/mixes/:id" against a path; returns params or null. */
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

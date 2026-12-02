/** The current page title, set by Page.svelte (or a detail page). */
export const pageTitle = $state({ value: '' })

export function setPageTitle(value: string): void {
  pageTitle.value = value
}

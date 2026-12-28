// J/K move through the page's rows (DataTable's data-nav-row), Enter opens
// the focused row's link (the browser does that: focus sits on it), O opens
// its address (data-open) in a new tab.

/** The rows J and K move through: those of the page, in order. */
function rows(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>("main [data-nav-row]"))
}

function current(all: HTMLElement[]): number {
  const a = document.activeElement
  return a ? all.findIndex((r) => r.contains(a)) : -1
}

/** Moves the focus one row down (1) or up (-1); false when there are no rows. */
export function moveRow(by: 1 | -1): boolean {
  const all = rows()
  if (all.length === 0) return false
  const i = current(all)
  const next = all[i < 0 ? (by > 0 ? 0 : all.length - 1) : Math.min(all.length - 1, Math.max(0, i + by))]
  const target = next.querySelector<HTMLElement>("[data-nav-link]") ?? next
  target.focus({ preventScroll: true })
  next.scrollIntoView({ block: "nearest" })
  return true
}

/** Opens the focused row's address; false when it has none. */
export function openRow(): boolean {
  const all = rows()
  const url = all[current(all)]?.dataset.open
  if (!url) return false
  window.open(url, "_blank", "noopener")
  return true
}

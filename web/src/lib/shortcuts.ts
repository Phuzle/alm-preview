// The app's single-key shortcuts (Settings can turn them off). A key only
// counts when nothing is being typed and no modifier is held.

export interface Shortcut {
  keys: string[]
  what: string
  where?: string
}

export const shortcuts: Shortcut[] = [
  { keys: ["/"], what: "Search previews (or this page's filter)" },
  { keys: ["N"], what: "New preview" },
  { keys: ["?"], what: "Show these shortcuts" },
  { keys: ["Space"], what: "Pause or follow the logs", where: "Logs" },
  { keys: ["Esc"], what: "Leave a search box, close a dialog" },
]

interface KeyLike {
  key: string
  metaKey: boolean
  ctrlKey: boolean
  altKey: boolean
  target: EventTarget | null
}

/** Is something being typed into t? */
export function typing(t: EventTarget | null): boolean {
  const el = t as { isContentEditable?: boolean; tagName?: string } | null
  if (!el || typeof el.tagName !== "string") return false
  return !!el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName)
}

/** Which shortcut e is, if any: "search", "new" or "help". */
export function shortcutFor(e: KeyLike, enabled: boolean): "search" | "new" | "help" | null {
  if (!enabled || e.metaKey || e.ctrlKey || e.altKey || typing(e.target)) return null
  // An open dialog takes its own keys.
  if (typeof document !== "undefined" && document.querySelector("[role=dialog]")) return null
  switch (e.key) {
    case "/":
      return "search"
    case "n":
    case "N":
      return "new"
    case "?":
      return "help"
  }
  return null
}

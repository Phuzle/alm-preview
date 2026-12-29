// The app's single-key shortcuts (Settings can turn them off). A key only
// counts when nothing is being typed and no modifier is held.

export interface Shortcut {
  keys: string[]
  what: string
  where?: string
}

export const shortcuts: Shortcut[] = [
  { keys: ["⌘", "K"], what: "Jump to a preview, service, address or action" },
  { keys: ["/"], what: "Filter this page's list" },
  { keys: ["J", "K"], what: "Move down and up a list" },
  { keys: ["Enter"], what: "Open the selected row" },
  { keys: ["O"], what: "Open the selected row's address" },
  { keys: ["N"], what: "New preview" },
  { keys: ["?"], what: "Show these shortcuts" },
  { keys: ["Space"], what: "Pause or follow the logs", where: "Logs" },
  { keys: ["[", "]"], what: "Previous or next service", where: "Logs" },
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

export type ShortcutName = "jump" | "search" | "new" | "help" | "down" | "up" | "open"

/**
 * Which shortcut e is, if any. ⌘K (Ctrl+K) works everywhere, even with
 * single keys off; single keys only when nothing is being typed.
 */
export function shortcutFor(e: KeyLike, enabled: boolean): ShortcutName | null {
  if ((e.metaKey || e.ctrlKey) && !e.altKey && (e.key === "k" || e.key === "K")) return "jump"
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
    case "j":
      return "down"
    case "k":
      return "up"
    case "o":
      return "open"
  }
  return null
}

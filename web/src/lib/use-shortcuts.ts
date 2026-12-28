import { useEffect, useRef } from "react"
import { shortcutFor, type ShortcutName } from "./shortcuts"

/**
 * Listens for the shortcuts. A handler that returns false didn't use the
 * key, which then does what it normally does.
 */
export function useShortcuts(enabled: boolean, on: Partial<Record<ShortcutName, () => boolean | void>>) {
  const ref = useRef(on)
  useEffect(() => {
    ref.current = on
  })
  useEffect(() => {
    const listener = (e: KeyboardEvent) => {
      const s = shortcutFor(e, enabled)
      const fn = s && ref.current[s]
      if (!fn) return
      if (fn() !== false) e.preventDefault()
    }
    window.addEventListener("keydown", listener)
    return () => window.removeEventListener("keydown", listener)
  }, [enabled])
}

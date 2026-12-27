import { useEffect, useRef } from "react"
import { shortcutFor } from "./shortcuts"

/** Listens for the single-key shortcuts while enabled. */
export function useShortcuts(enabled: boolean, on: { search: () => boolean; new: () => void; help: () => void }) {
  const ref = useRef(on)
  useEffect(() => {
    ref.current = on
  })
  useEffect(() => {
    const listener = (e: KeyboardEvent) => {
      const s = shortcutFor(e, enabled)
      if (!s) return
      if (s === "search") {
        if (ref.current.search()) e.preventDefault()
        return
      }
      e.preventDefault()
      ref.current[s]()
    }
    window.addEventListener("keydown", listener)
    return () => window.removeEventListener("keydown", listener)
  }, [enabled])
}

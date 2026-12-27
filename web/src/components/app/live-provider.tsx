import { useEffect, useState, type ReactNode } from "react"
import type { Stale } from "@/lib/api-types"
import { LiveContext, type Live } from "@/lib/live-context"
import { queryClient } from "@/lib/query"

/**
 * The app's one EventSource. Events only name the API paths that are out of
 * date; those queries are refetched. After a reconnect everything on screen
 * is. The stream is closed while the tab is hidden (alm's proxy is HTTP/1.1
 * for now, so connections are scarce).
 */
export function LiveProvider({ children, enabled }: { children: ReactNode; enabled: boolean }) {
  const [live, setLive] = useState<Live>("connecting")
  useEffect(() => {
    if (!enabled) return
    let es: EventSource | null = null
    let wasLost = document.hidden // hidden from the start: refetch when shown
    const open = () => {
      if (es) return
      setLive("connecting")
      es = new EventSource("/api/app/events")
      es.onopen = () => {
        setLive("live")
        if (wasLost) queryClient.invalidateQueries()
        wasLost = false
      }
      es.onerror = () => {
        // EventSource retries by itself ("retry: 3000" from the API).
        wasLost = true
        setLive("lost")
        if (es?.readyState === EventSource.CLOSED) {
          es = null
          window.setTimeout(open, 5000)
        }
      }
      es.addEventListener("stale", (ev) => {
        let st: Stale
        try {
          st = JSON.parse((ev as MessageEvent).data) as Stale
        } catch {
          return
        }
        for (const p of st.paths ?? []) queryClient.invalidateQueries({ queryKey: [p], exact: true })
      })
    }
    const close = () => {
      es?.close()
      es = null
    }
    const onVis = () => {
      if (document.hidden) {
        close()
        setLive("paused")
        wasLost = true
      } else open()
    }
    if (!document.hidden) open()
    document.addEventListener("visibilitychange", onVis)
    return () => {
      document.removeEventListener("visibilitychange", onVis)
      close()
    }
  }, [enabled])
  return <LiveContext.Provider value={live}>{children}</LiveContext.Provider>
}

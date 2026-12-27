// The popup's live list: the API's /api/events stream (a whole snapshot per
// change), read with fetch because EventSource can't send the token. Each
// snapshot replaces the /api/previews query's data.

import { useEffect, useState } from "react"
import { apiOptions } from "@/lib/api"
import type { Snapshot } from "@/lib/api-types"
import { queryClient } from "@/lib/query"
import { readSSE } from "../../../extension/src/lib/sse"

export type Conn = "connecting" | "live" | "down" | "unpaired"

export function useLiveSnapshot(enabled: boolean, onSnapshot: (s: Snapshot) => void, onUnpaired: () => void): Conn {
  const [conn, setConn] = useState<Conn>("connecting")
  useEffect(() => {
    if (!enabled) return
    const ctl = new AbortController()
    ;(async () => {
      while (!ctl.signal.aborted) {
        try {
          const resp = await fetch(apiOptions.base + "/api/events", {
            headers: { Authorization: `Bearer ${apiOptions.token}` },
            signal: ctl.signal,
            cache: "no-store",
          })
          if (resp.status === 401) {
            onUnpaired()
            return
          }
          if (!resp.ok || !resp.body) throw new Error(String(resp.status))
          setConn("live")
          await readSSE(resp.body, (ev) => {
            if (ev.event !== "snapshot") return
            const snap = JSON.parse(ev.data) as Snapshot
            queryClient.setQueryData(["/api/previews"], snap)
            onSnapshot(snap)
          })
        } catch {
          // retried below
        }
        if (ctl.signal.aborted) return
        setConn("down")
        await new Promise((r) => setTimeout(r, 3000))
      }
    })()
    return () => ctl.abort()
  }, [enabled, onSnapshot, onUnpaired])
  return enabled ? conn : "unpaired"
}

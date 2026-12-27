import { useEffect, useRef, useState } from "react"
import { formatTime, LogBuffer, MAX_LINES, splitNDJSON, START_LINES } from "./logs"

export type StreamState = "connecting" | "live" | "ended" | "lost" | "paused" | "failed"

/**
 * Reads /api/previews/{id}/logs/stream with fetch: the last 500 lines
 * first, then new ones as they come. Reconnects from the last line's time
 * (with a visible note), and only streams while the page is visible.
 */
export function useLogStream(apiPath: string) {
  const buf = useRef(new LogBuffer())
  const [version, setVersion] = useState(0)
  const [state, setState] = useState<StreamState>("connecting")
  const [error, setError] = useState("")

  useEffect(() => {
    // One buffer per mount: the page remounts this for another preview.
    const b = buf.current
    let ctrl: AbortController | null = null
    let timer = 0
    let attempt = 0
    let connected = false // once: later connections resume
    let pausedAt = ""
    let endedBefore = false // the last stream ran out (no container ran): nothing was missed
    let endedCount = 0
    let frame = 0
    let disposed = false
    const render = () => {
      if (frame) return
      frame = requestAnimationFrame(() => {
        frame = 0
        setVersion((v) => v + 1)
      })
    }
    const retry = (ms: number) => {
      window.clearTimeout(timer)
      timer = window.setTimeout(connect, ms)
    }
    const connect = async () => {
      if (disposed || ctrl) return
      if (document.hidden) {
        setState("paused")
        return
      }
      const since = b.lastRaw
      const qs = new URLSearchParams({ tail: String(since ? MAX_LINES : START_LINES) })
      if (since) qs.set("since", since)
      const c = new AbortController()
      ctrl = c
      setState("connecting")
      try {
        const res = await fetch(`${apiPath}/logs/stream?${qs}`, { credentials: "same-origin", signal: c.signal })
        if (!res.ok) {
          const body = (await res.json().catch(() => ({}))) as { error?: string }
          const msg = body.error ?? `${res.status} ${res.statusText}`
          if (res.status === 401 || res.status === 404) {
            setError(msg)
            setState("failed")
            ctrl = null
            return
          }
          throw new Error(msg)
        }
        if (connected && !endedBefore) {
          const now = formatTime(new Date().toISOString())
          b.resume(
            pausedAt
              ? `Paused while the tab was hidden (${pausedAt}); went on at ${now} from ${formatTime(since) || "the start"}. Lines Docker no longer keeps are missing.`
              : `Reconnected at ${now}, from ${formatTime(since) || "the start"}. Lines Docker no longer keeps are missing.`,
          )
          pausedAt = ""
          render()
        }
        connected = true
        attempt = 0
        setError("")
        setState("live")
        const reader = res.body!.getReader()
        const dec = new TextDecoder()
        let rest = ""
        let ended = false
        for (;;) {
          const { done, value } = await reader.read()
          if (done) break
          const out = splitNDJSON(rest + dec.decode(value, { stream: true }))
          rest = out.rest
          for (const ev of out.events) {
            if (ev.k === "ping") continue
            if (ev.k === "end") {
              ended = true
              continue
            }
            if (ev.k === "error") {
              setError(ev.error ?? "the log stream failed")
              continue
            }
            b.add(ev)
          }
          render()
        }
        ctrl = null
        // Every container stopped, or the API went away: try again later,
        // less often while nothing runs.
        endedBefore = ended
        endedCount = ended ? endedCount + 1 : 0
        setState(ended ? "ended" : "lost")
        retry(ended ? Math.min(5000 * endedCount, 30000) : 2000)
      } catch (e) {
        ctrl = null
        if (c.signal.aborted || disposed) return
        setError((e as Error).message)
        setState("lost")
        attempt++
        retry(Math.min(1000 * 2 ** attempt, 15000))
      }
    }
    const onVis = () => {
      if (document.hidden) {
        window.clearTimeout(timer)
        if (ctrl) {
          ctrl.abort()
          ctrl = null
          pausedAt = formatTime(new Date().toISOString())
        }
        setState("paused")
      } else {
        connect()
      }
    }
    document.addEventListener("visibilitychange", onVis)
    connect()
    return () => {
      disposed = true
      document.removeEventListener("visibilitychange", onVis)
      window.clearTimeout(timer)
      cancelAnimationFrame(frame)
      ctrl?.abort()
    }
  }, [apiPath])

  return { buffer: buf.current, version, state, error }
}

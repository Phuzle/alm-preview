import { ArrowDown, Download, Pause, Play, Search } from "lucide-react"
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import { LogServiceList, LogServiceSelect } from "@/components/app/log-service-list"
import { choose, serviceRows, showServiceColumn, step, type SvcInfo } from "@/lib/log-services"
import { filterLines, formatTime, MAX_LINES, serviceColor, START_LINES } from "@/lib/logs"
import { useRouter } from "@/lib/router-context"
import { typing } from "@/lib/shortcuts"
import type { Settings } from "@/lib/api-types"
import { useApi } from "@/lib/query"
import { useLogStream, type StreamState } from "@/lib/use-log-stream"
import { cn } from "@/lib/utils"

const stateWord: Record<StreamState, [string, string]> = {
  connecting: ["Connecting…", "bg-zinc-500"],
  live: ["Live", "bg-green-500"],
  ended: ["Stopped: no container is running", "bg-zinc-500"],
  lost: ["Connection lost, retrying", "bg-amber-500"],
  paused: ["Paused while hidden", "bg-zinc-500"],
  failed: ["Can't read logs", "bg-red-500"],
}

export function LogsView({ apiPath, services: known, resting, id }: { apiPath: string; services: SvcInfo[]; resting: boolean; id: string }) {
  const { search, setParams } = useRouter()
  const svc = (search.get("svc") ?? "").split(",").filter(Boolean)
  const q = search.get("q") ?? ""
  const errors = search.get("errors") === "1"
  const { buffer, version, state, error } = useLogStream(apiPath)
  const [following, setFollowing] = useState(true)
  const box = useRef<HTMLDivElement>(null)

  // Services: the manifest's, then any the stream names.
  const infos = useMemo(() => {
    const out = [...known]
    for (const l of buffer.lines) if (l.service && !out.some((s) => s.name === l.service)) out.push({ name: l.service })
    return out
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [known, version])
  const services = useMemo(() => infos.map((s) => s.name), [infos])

  // Error lines per service since the page opened (the buffer keeps counting what it drops).
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const errorsBy = useMemo(() => buffer.errorsBy, [version])
  const rows = useMemo(() => serviceRows(infos, errorsBy, resting), [infos, errorsBy, resting])
  const svcKey = svc.join(",")
  const lines = useMemo(
    () => filterLines(buffer.lines, { svc: svcKey ? svcKey.split(",") : [], q, errors }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [version, svcKey, q, errors],
  )

  useLayoutEffect(() => {
    if (following && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [lines, following])

  const pick = (name: string | null, add = false) => {
    const next = choose(svc, name, add, services.length)
    setParams({ svc: next.length ? next.join(",") : null })
  }

  // Space pauses and resumes following; [ and ] step through the services.
  // Neither while something is being typed, a dialog is open, or single-key
  // shortcuts are off in Settings.
  const enabled = useApi<Settings>("/api/settings").data?.shortcuts ?? true
  const order = rows.map((r) => r.name)
  const keys = useRef({ order, svc, pick, enabled })
  useLayoutEffect(() => {
    keys.current = { order, svc, pick, enabled }
  })
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (!keys.current.enabled || typing(e.target) || e.metaKey || e.ctrlKey || e.altKey) return
      if (document.querySelector("[role=dialog]")) return
      if (e.key === " ") {
        if ((e.target as HTMLElement | null)?.tagName === "BUTTON") return
        e.preventDefault()
        setFollowing((f) => !f)
      } else if (e.key === "[" || e.key === "]") {
        e.preventDefault()
        const k = keys.current
        k.pick(step(k.order, k.svc, e.key === "]" ? 1 : -1))
      }
    }
    window.addEventListener("keydown", on)
    return () => window.removeEventListener("keydown", on)
  }, [])

  const download = () => {
    const text = lines
      .filter((l) => !l.note)
      .map((l) => `${l.time} ${l.service} ${l.text}`)
      .join("\n")
    const url = URL.createObjectURL(new Blob([text + "\n"], { type: "text/plain" }))
    const a = document.createElement("a")
    a.href = url
    a.download = `${id.replace("/", "-")}-logs.txt`
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  const [word, dot] = stateWord[state]
  const withSvc = showServiceColumn(svc, services.length)
  const many = services.length > 1 // one service needs no list
  const errorCount = useMemo(() => buffer.lines.filter((l) => l.error).length, [buffer, version]) // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        {many && <LogServiceSelect rows={rows} selected={svc} onChoose={(n) => pick(n)} className="w-full sm:hidden" />}
        <label className="flex h-[34px] max-w-sm min-w-0 flex-[1_1_200px] items-center gap-2 rounded-lg border bg-card px-2.5 text-muted-foreground focus-within:ring-2 focus-within:ring-ring/50">
          <Search className="size-3.5" aria-hidden="true" />
          <input
            data-page-search
            aria-label="Filter log lines"
            placeholder="Filter lines"
            value={q}
            onChange={(e) => setParams({ q: e.target.value })}
            onKeyDown={(e) => {
              if (e.key === "Escape") (e.target as HTMLInputElement).blur()
            }}
            className="min-w-0 grow bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
          />
          <Kbd>/</Kbd>
        </label>
        <label className="flex items-center gap-1.5 text-xs text-foreground/90">
          <input type="checkbox" checked={errors} onChange={(e) => setParams({ errors: e.target.checked ? "1" : null })} className="accent-indigo-500" />
          Errors only{errorCount > 0 && <span className="text-red-700 dark:text-red-300">({errorCount})</span>}
        </label>
        <span className="grow" />
        <span role="status" title={error || undefined} className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
          <span aria-hidden="true" className={cn("size-[7px] rounded-full", dot)} />
          {word}
          {state === "live" && (following ? ", following" : ", paused")}
        </span>
        <Button variant="outline" size="sm" onClick={() => setFollowing((f) => !f)}>
          {following ? <Pause /> : <Play />}
          {following ? "Pause" : "Follow"} <Kbd>Space</Kbd>
        </Button>
        <Button variant="outline" size="sm" onClick={download} disabled={lines.length === 0}>
          <Download /> Download
        </Button>
      </div>

      {state === "failed" && (
        <p className="rounded-lg border border-red-300 bg-red-50 p-3 text-sm text-red-800 dark:border-red-900 dark:bg-red-950/30 dark:text-red-200">{error}</p>
      )}

      <div className="flex h-[calc(100svh-290px)] min-h-[400px] gap-3">
        {many && <LogServiceList rows={rows} selected={svc} onChoose={pick} className="hidden w-[220px] shrink-0 sm:flex" />}
        <div className="relative flex min-w-0 grow flex-col overflow-hidden rounded-xl border bg-logs">
          <div
            ref={box}
            role="log"
            aria-label="Log lines"
            aria-live="off"
            tabIndex={0}
            onScroll={(e) => {
              const el = e.currentTarget
              const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 40
              if (!atBottom && following) setFollowing(false)
              else if (atBottom && !following) setFollowing(true)
            }}
            className="min-h-0 grow overflow-auto py-2.5 font-mono text-xs leading-[1.75] outline-none"
          >
            {lines.length === 0 && (
              <p className="px-4 text-muted-foreground">
                {buffer.lines.length
                  ? "No line matches the filter."
                  : state === "connecting"
                    ? "Reading logs…"
                    : state === "paused"
                      ? "Paused while this tab is hidden."
                      : "No log lines yet."}
              </p>
            )}
            {lines.map((l) =>
              l.note ? (
                <div
                  key={l.id}
                  className="mx-4 my-1 w-fit rounded-md border border-dashed border-zinc-400 px-2.5 py-0.5 font-sans text-[11px] text-muted-foreground dark:border-zinc-600"
                >
                  {l.note}
                </div>
              ) : (
                <div key={l.id} className={cn("flex gap-3.5 px-4 whitespace-pre", l.error && "bg-red-100 dark:bg-red-950/40")}>
                  <span className="shrink-0 text-zinc-500 dark:text-zinc-600" title={l.time}>
                    {formatTime(l.time)}
                  </span>
                  {withSvc && <span className={cn("w-20 shrink-0 truncate", serviceColor(l.service, services))}>{l.service}</span>}
                  <span className={cn(l.error ? "text-red-800 dark:text-red-200" : "text-foreground/85")}>{l.text}</span>
                </div>
              ),
            )}
          </div>
          {!following && (
            <Button
              size="sm"
              className="absolute right-4 bottom-12 shadow-lg"
              onClick={() => {
                setFollowing(true)
                if (box.current) box.current.scrollTop = box.current.scrollHeight
              }}
            >
              <ArrowDown /> Jump to newest
            </Button>
          )}
          <div className="flex flex-wrap gap-4 border-t px-4 py-2 text-[11px] text-muted-foreground">
            <span>
              Last {START_LINES} lines first, {MAX_LINES.toLocaleString()} kept{buffer.dropped > 0 ? ` (${buffer.dropped.toLocaleString()} older dropped)` : ""}
            </span>
            <span>Following pauses when you scroll up</span>
            <span className="grow" />
            <span>
              In a terminal: <span className="font-mono text-foreground/80">alm pv logs {id} -f</span>
            </span>
          </div>
        </div>
      </div>
    </div>
  )
}

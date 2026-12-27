import { ArrowDown, Download, Pause, Play, Search } from "lucide-react"
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import { filterLines, formatTime, MAX_LINES, serviceColor, START_LINES } from "@/lib/logs"
import { useRouter } from "@/lib/router-context"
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

export function LogsView({ apiPath, services: known, id }: { apiPath: string; services: string[]; id: string }) {
  const { search, setParams } = useRouter()
  const svc = (search.get("svc") ?? "").split(",").filter(Boolean)
  const q = search.get("q") ?? ""
  const errors = search.get("errors") === "1"
  const { buffer, version, state, error } = useLogStream(apiPath)
  const [following, setFollowing] = useState(true)
  const box = useRef<HTMLDivElement>(null)

  // Services: the manifest's, then any the stream names.
  const services = useMemo(() => {
    const out = [...known]
    for (const l of buffer.lines) if (l.service && !out.includes(l.service)) out.push(l.service)
    return out
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [known, version])
  const svcKey = svc.join(",")
  const lines = useMemo(
    () => filterLines(buffer.lines, { svc: svcKey ? svcKey.split(",") : [], q, errors }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [version, svcKey, q, errors],
  )

  useLayoutEffect(() => {
    if (following && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [lines, following])

  // Space pauses and resumes following, unless something is being typed.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null
      if (e.key !== " " || (t && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT", "BUTTON"].includes(t.tagName)))) return
      e.preventDefault()
      setFollowing((f) => !f)
    }
    window.addEventListener("keydown", on)
    return () => window.removeEventListener("keydown", on)
  }, [])

  const toggleSvc = (name: string | null) => {
    if (name === null) return setParams({ svc: null })
    const next = svc.includes(name) ? svc.filter((s) => s !== name) : [...svc, name]
    setParams({ svc: next.length && next.length < services.length ? next.join(",") : null })
  }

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
  const errorCount = useMemo(() => buffer.lines.filter((l) => l.error).length, [buffer, version]) // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <div role="group" aria-label="Services" className="flex flex-wrap gap-1 rounded-lg border bg-card p-[3px]">
          <button
            type="button"
            aria-pressed={svc.length === 0}
            onClick={() => toggleSvc(null)}
            className={cn(
              "h-7 rounded-md px-2.5 text-xs font-medium text-muted-foreground hover:text-foreground",
              svc.length === 0 && "bg-accent text-accent-foreground",
            )}
          >
            all
          </button>
          {services.map((s) => (
            <button
              key={s}
              type="button"
              aria-pressed={svc.includes(s)}
              onClick={() => toggleSvc(s)}
              className={cn(
                "h-7 rounded-md px-2.5 font-mono text-xs font-medium hover:bg-accent/60",
                serviceColor(s, services),
                svc.includes(s) ? "bg-accent" : "opacity-80",
              )}
            >
              {s}
            </button>
          ))}
        </div>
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

      <div className="relative flex flex-col overflow-hidden rounded-xl border bg-logs">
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
          className="h-[calc(100svh-330px)] min-h-[360px] overflow-auto py-2.5 font-mono text-xs leading-[1.75] outline-none"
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
                <span className={cn("w-20 shrink-0 truncate", serviceColor(l.service, services))}>{l.service}</span>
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
  )
}

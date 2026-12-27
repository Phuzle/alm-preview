import { useState } from "react"
import { Search } from "lucide-react"
import type { HostInfo, Snapshot } from "@/lib/api-types"
import { StateDot } from "@/components/app/state"
import { cn } from "@/lib/utils"
import { backendNote, backendsFor, control, filterBackends, headerRules, slugOf, type Backend, type TabHeader } from "./logic"

interface Props {
  snap: Snapshot
  info: HostInfo
  active?: TabHeader
  wakeSeconds: (id: string) => number | undefined
  busy: boolean
  onPick: (b: Backend) => void
  onClearStale: () => void
}

/** "This tab": which preview answers it, and the backend switch for this tab only. */
export function ThisTab({ snap, info, active, wakeSeconds, busy, onPick, onClearStale }: Props) {
  const backends = backendsFor(snap, info, active)
  const [hover, setHover] = useState<Backend | null>(null)
  const [q, setQ] = useState("")
  const on = backends.find((b) => b.on) ?? backends[0]
  const shown = hover ?? on
  const kind = control(backends.length)
  // A header this tab still sends whose rule is gone.
  const stale =
    active && !headerRules(snap, info.host).some((r) => r.header?.name.toLowerCase() === active.name.toLowerCase() && r.header.value === active.value)

  const item = (b: Backend, list: boolean) => (
    <button
      key={b.id}
      role="radio"
      aria-checked={b.on}
      disabled={busy}
      title={b.id}
      onClick={() => !b.on && onPick(b)}
      onMouseEnter={() => setHover(b)}
      onMouseLeave={() => setHover(null)}
      onFocus={() => setHover(b)}
      onBlur={() => setHover(null)}
      className={cn(
        "flex min-w-0 items-center gap-1.5 rounded-md text-xs font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring/60 disabled:opacity-60",
        list ? "h-8 w-full px-2.5 text-left hover:bg-muted" : "h-8 justify-center px-2",
        b.on ? "bg-background text-violet-700 shadow-sm dark:bg-zinc-700 dark:text-violet-200" : "text-foreground/80",
      )}
    >
      <StateDot kind={b.look.kind} className="size-[7px]" />
      <span className="truncate">{b.label}</span>
      {list && b.look.kind !== "running" && <span className="ml-auto shrink-0 text-[11px] text-muted-foreground">{b.look.word}</span>}
    </button>
  )

  return (
    <section className="flex flex-col gap-2.5 border-b border-border/60 px-3.5 py-3.5" aria-label="This tab">
      <div className="flex min-w-0 items-baseline gap-2">
        <span className="text-[11px] font-bold tracking-[0.06em] text-violet-700 uppercase dark:text-violet-300">This tab</span>
        <span className="truncate font-mono text-xs text-muted-foreground" title={info.host}>
          {info.host}
        </span>
      </div>
      <div className="text-[13px] text-foreground/80">
        {info.current ? `${info.project}.localhost shows ` : ""}
        <strong className="font-semibold text-foreground">{slugOf(info.id)}</strong>
        {` · ${info.service}`}
        {on && !on.own && (
          <>
            {", answered by "}
            <strong className="font-semibold text-violet-700 dark:text-violet-300">{on.label}</strong>
          </>
        )}
      </div>
      {kind === "segmented" && (
        <div
          role="radiogroup"
          aria-label="Backend for this tab"
          className="grid gap-1 rounded-lg bg-muted p-[3px]"
          style={{ gridTemplateColumns: `repeat(${backends.length}, minmax(0, 1fr))` }}
        >
          {backends.map((b) => item(b, false))}
        </div>
      )}
      {kind === "list" && (
        <div className="flex flex-col gap-1 rounded-lg bg-muted p-1">
          <label className="flex h-8 items-center gap-2 rounded-md bg-background px-2 text-muted-foreground focus-within:ring-2 focus-within:ring-ring/50">
            <Search className="size-3.5" aria-hidden="true" />
            <input
              aria-label="Find a backend"
              placeholder={`Find among ${backends.length} backends`}
              value={q}
              onChange={(e) => setQ(e.target.value)}
              className="min-w-0 grow bg-transparent text-xs text-foreground outline-none placeholder:text-muted-foreground"
            />
          </label>
          <div role="radiogroup" aria-label="Backend for this tab" className="flex max-h-[168px] flex-col overflow-y-auto">
            {filterBackends(backends, q).map((b) => item(b, true))}
          </div>
        </div>
      )}
      {kind !== "none" && shown && (
        <div aria-live="polite" className={cn("text-xs", shown.own ? "text-muted-foreground" : "text-violet-800 dark:text-violet-300")}>
          {backendNote(shown, slugOf(info.id), wakeSeconds(shown.id))}
        </div>
      )}
      {kind === "none" && <div className="text-xs text-muted-foreground">No other preview of {info.project} to switch to.</div>}
      {stale && active && (
        <div className="text-xs text-red-700 dark:text-red-300">
          {`This tab sends ${active.name}: ${active.value}, but that rule is gone. `}
          <button className="font-semibold underline" onClick={onClearStale}>
            Stop sending it
          </button>
        </div>
      )}
    </section>
  )
}

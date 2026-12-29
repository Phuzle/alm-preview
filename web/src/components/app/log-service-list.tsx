import { Search } from "lucide-react"
import { useRef, useState, type KeyboardEvent, type MouseEvent } from "react"
import { narrow, type SvcRow } from "@/lib/log-services"
import type { Tone } from "@/lib/pill"
import { cn } from "@/lib/utils"

const dot: Record<Tone, string> = {
  ok: "bg-green-500",
  idle: "bg-zinc-400 dark:bg-zinc-500",
  warn: "bg-amber-500",
  bad: "bg-red-500",
}

function Dot({ row }: { row: SvcRow }) {
  return (
    <span
      aria-hidden="true"
      title={row.word || undefined}
      className={cn("size-[7px] shrink-0 rounded-full", row.word ? dot[row.tone] : "border border-zinc-400 dark:border-zinc-500")}
    />
  )
}

function rowsOf(list: HTMLElement | null): HTMLButtonElement[] {
  return list ? [...list.querySelectorAll<HTMLButtonElement>("[data-svc-row]")] : []
}

/** The services beside the log: a filter, "All services", then each
 * service (trouble first). A click picks one, Cmd/Ctrl-click adds one;
 * ↑/↓ move, Enter picks. */
export function LogServiceList({
  rows,
  selected,
  onChoose,
  className,
}: {
  rows: SvcRow[]
  selected: string[]
  onChoose: (name: string | null, add: boolean) => void
  className?: string
}) {
  const [q, setQ] = useState("")
  const list = useRef<HTMLUListElement>(null)
  const shown = narrow(rows, q)
  const firstCalm = shown.findIndex((r) => !r.trouble)

  const move = (from: HTMLElement, by: number | "start" | "end") => {
    const all = rowsOf(list.current)
    if (!all.length) return
    const i = all.indexOf(from as HTMLButtonElement)
    const next = by === "start" ? 0 : by === "end" ? all.length - 1 : Math.min(all.length - 1, Math.max(0, i + by))
    all[next]?.focus()
  }

  const onRowKey = (e: KeyboardEvent<HTMLButtonElement>, name: string | null) => {
    const keys: Record<string, number | "start" | "end"> = { ArrowDown: 1, ArrowUp: -1, Home: "start", End: "end" }
    if (e.key in keys) {
      e.preventDefault()
      if (e.key === "ArrowUp" && rowsOf(list.current)[0] === e.currentTarget) return filter.current?.focus()
      return move(e.currentTarget, keys[e.key])
    }
    if (e.key === "Enter") {
      e.preventDefault()
      onChoose(name, e.metaKey || e.ctrlKey)
    }
  }
  const onClick = (e: MouseEvent, name: string | null) => onChoose(name, e.metaKey || e.ctrlKey)
  const filter = useRef<HTMLInputElement>(null)

  return (
    <nav aria-label="Services" className={cn("flex min-h-0 flex-col overflow-hidden rounded-xl border bg-card", className)}>
      <label className="flex h-10 shrink-0 items-center gap-2 border-b px-3 text-muted-foreground focus-within:text-foreground">
        <Search className="size-3.5 shrink-0" aria-hidden="true" />
        <input
          ref={filter}
          aria-label="Filter services"
          placeholder="Filter services"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault()
              rowsOf(list.current)[q ? 1 : 0]?.focus()
            } else if (e.key === "Enter" && q && shown.length) {
              e.preventDefault()
              onChoose(shown[0].name, e.metaKey || e.ctrlKey)
            } else if (e.key === "Escape") {
              if (q) setQ("")
              else e.currentTarget.blur()
            }
          }}
          className="min-w-0 grow bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
        />
      </label>
      <ul ref={list} className="m-0 min-h-0 grow list-none overflow-y-auto p-1.5">
        <li>
          <button
            type="button"
            data-svc-row
            aria-pressed={selected.length === 0}
            onClick={(e) => onClick(e, null)}
            onKeyDown={(e) => onRowKey(e, null)}
            className={row(selected.length === 0)}
          >
            <span className="truncate">All services</span>
            <span className="ml-auto text-[11px] text-muted-foreground tabular-nums">{rows.length}</span>
          </button>
        </li>
        {shown.map((r, i) => (
          <li key={r.name} className={cn(i === firstCalm && firstCalm > 0 && "mt-1 border-t pt-1")}>
            <button
              type="button"
              data-svc-row
              aria-pressed={selected.includes(r.name)}
              title={r.name}
              onClick={(e) => onClick(e, r.name)}
              onKeyDown={(e) => onRowKey(e, r.name)}
              className={row(selected.includes(r.name))}
            >
              <Dot row={r} />
              <span className="truncate">{r.name}</span>
              {r.word && <span className="sr-only">, {r.word}</span>}
              {r.errors > 0 && (
                <span
                  className="ml-auto pl-1 text-[11px] text-red-700 tabular-nums dark:text-red-300"
                  title={`${r.errors} error ${r.errors === 1 ? "line" : "lines"} since this page opened`}
                >
                  {r.errors}
                  <span className="sr-only"> error lines</span>
                </span>
              )}
            </button>
          </li>
        ))}
        {q && shown.length === 0 && <li className="px-2.5 py-2 text-xs text-muted-foreground">No service matches.</li>}
      </ul>
    </nav>
  )
}

const row = (on: boolean) =>
  cn(
    "flex h-8 w-full items-center gap-2 rounded-md px-2.5 text-left text-[13px] outline-none",
    "hover:bg-foreground/6 focus-visible:ring-2 focus-visible:ring-ring/60",
    on ? "bg-indigo-500/12 font-medium text-foreground dark:bg-indigo-400/16" : "text-foreground/85",
  )

/** The list as a select menu, for phones. */
export function LogServiceSelect({
  rows,
  selected,
  onChoose,
  className,
}: {
  rows: SvcRow[]
  selected: string[]
  onChoose: (name: string | null) => void
  className?: string
}) {
  const value = selected.length === 0 ? "" : selected.length === 1 ? selected[0] : "\u0000several"
  return (
    <select
      aria-label="Service"
      value={value}
      onChange={(e) => onChoose(e.target.value || null)}
      className={cn("h-9 rounded-lg border bg-card px-2.5 text-[13px] text-foreground", className)}
    >
      <option value="">All services ({rows.length})</option>
      {selected.length > 1 && (
        <option value={"\u0000several"} disabled>
          {selected.join(", ")}
        </option>
      )}
      {rows.map((r) => (
        <option key={r.name} value={r.name}>
          {r.name}
          {r.trouble ? ` · ${r.word}` : ""}
          {r.errors > 0 ? ` · ${r.errors} errors` : ""}
        </option>
      ))}
    </select>
  )
}

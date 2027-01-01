import { ChevronDown } from "lucide-react"
import { useRef, useState } from "react"
import type { HostInfo, Snapshot } from "@/lib/api-types"
import { StatePill } from "@/components/app/parts"
import { StateDot } from "@/components/app/state"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { classify } from "@/lib/states"
import { cn } from "@/lib/utils"
import { backendNote, backendsFor, control, filterBackends, headerRules, rowOf, slugOf, tabFix, type Backend, type TabHeader } from "./logic"

interface Props {
  snap: Snapshot
  info: HostInfo
  active?: TabHeader
  wakeSeconds: (id: string) => number | undefined
  busy: boolean
  /** Whose action is running, so its button says so. */
  working: Set<string>
  onPick: (b: Backend) => void
  onClearStale: () => void
  onFix: (id: string, action: "wake" | "start" | "restart") => void
  onOpen: (id: string, tab?: "logs") => void
}

const fixWord = { wake: ["Wake", "Waking…"], start: ["Start", "Starting…"], restart: ["Restart", "Restarting…"] } as const

/** "This tab": the preview that answers it, its one fix, and the backend
 * switch for this tab only (buttons up to three, a menu beyond). */
export function ThisTab({ snap, info, active, wakeSeconds, busy, working, onPick, onClearStale, onFix, onOpen }: Props) {
  const backends = backendsFor(snap, info, active)
  const [hover, setHover] = useState<Backend | null>(null)
  const on = backends.find((b) => b.on) ?? backends[0]
  const shown = hover ?? on
  const kind = control(backends.length)
  const answering = rowOf(snap, on?.id ?? info.id)
  const look = classify(answering?.state)
  const fix = tabFix(look.kind)
  // A header this tab still sends whose rule is gone.
  const stale =
    active && !headerRules(snap, info.host).some((r) => r.header?.name.toLowerCase() === active.name.toLowerCase() && r.header.value === active.value)
  // A filter at the top of the menu once it is long.
  const [q, setQ] = useState("")
  const filter = useRef<HTMLInputElement>(null)
  const long = backends.length > 8
  const listed = long ? filterBackends(backends, q) : backends
  const name = (b: Backend) => (b.own ? slugOf(b.id) : b.label)

  return (
    <section aria-label="This tab" className="glass flex flex-col gap-3 p-3.5">
      <div className="flex min-w-0 items-center gap-2">
        <span className="shrink-0 text-xs text-subtle">This tab</span>
        <span className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={info.host}>
          {info.host}
        </span>
      </div>
      <div className="flex min-w-0 items-center gap-2.5">
        <button
          type="button"
          onClick={() => answering && onOpen(answering.id)}
          className="min-w-0 truncate rounded text-left text-[15px] font-medium text-foreground outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/60"
          title={`Open ${answering?.id ?? info.id} in the dashboard`}
        >
          {answering?.id ?? info.id}
        </button>
        <StatePill state={answering?.state} />
        <span className="grow" />
        {answering && fix && (
          <button
            type="button"
            className={cn("btn h-8 shrink-0 px-3 text-[13px]", fix !== "restart" && "btn-primary")}
            disabled={working.has(answering.id)}
            onClick={() => onFix(answering.id, fix)}
          >
            {fixWord[fix][working.has(answering.id) ? 1 : 0]}
          </button>
        )}
      </div>
      {look.kind === "failing" && answering && (
        <div className="-mt-1.5 flex min-w-0 items-center gap-2 text-xs">
          <span className="min-w-0 truncate font-mono text-red-700 dark:text-red-300" title={answering.trouble || look.detail}>
            {answering.trouble || look.detail || "failing"}
          </span>
          <button type="button" className="link shrink-0" onClick={() => onOpen(answering.id, "logs")}>
            Logs
          </button>
        </div>
      )}
      {kind !== "none" && on && (
        <div className="flex flex-col gap-1.5">
          <span className="text-xs text-subtle">Backend for this tab</span>
          {kind === "segmented" ? (
            <div
              role="radiogroup"
              aria-label="Backend for this tab"
              className="well grid"
              style={{ gridTemplateColumns: `repeat(${backends.length}, minmax(0, 1fr))` }}
            >
              {backends.map((b) => (
                <button
                  key={b.id}
                  type="button"
                  role="radio"
                  aria-checked={b.on}
                  disabled={busy}
                  title={b.id}
                  onClick={() => !b.on && onPick(b)}
                  onMouseEnter={() => setHover(b)}
                  onMouseLeave={() => setHover(null)}
                  onFocus={() => setHover(b)}
                  onBlur={() => setHover(null)}
                  className="seg min-w-0 justify-center gap-1.5 px-2 disabled:opacity-60"
                >
                  <StateDot kind={b.look.kind} className="size-[7px]" />
                  <span className="truncate">{name(b)}</span>
                </button>
              ))}
            </div>
          ) : (
            <DropdownMenu
              onOpenChange={(open) => {
                setQ("")
                if (open && long) setTimeout(() => filter.current?.focus(), 0)
              }}
            >
              <DropdownMenuTrigger asChild>
                <button type="button" aria-label="Backend for this tab" disabled={busy} className="btn h-9 w-full justify-start disabled:opacity-60">
                  <StateDot kind={on.look.kind} className="size-[7px]" />
                  <span className="truncate">{on.own ? `${slugOf(on.id)} (its own)` : on.label}</span>
                  <span className="ml-auto shrink-0 text-xs text-muted-foreground">{backends.length - 1} others</span>
                  <ChevronDown className="size-4 shrink-0 text-muted-foreground" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent
                align="start"
                collisionPadding={8}
                className="max-h-[var(--radix-dropdown-menu-content-available-height)] w-[var(--radix-dropdown-menu-trigger-width)] overflow-y-auto"
              >
                {long && (
                  <div className="sticky top-0 z-10 bg-popover p-1 pb-1.5">
                    <input
                      ref={filter}
                      aria-label="Find a backend"
                      placeholder={`Find among ${backends.length}`}
                      value={q}
                      onChange={(e) => setQ(e.target.value)}
                      // Typing is for the field, not the menu's type-to-jump; Down goes to the first match, Escape closes.
                      onKeyDown={(e) => {
                        if (e.key === "ArrowDown") {
                          e.preventDefault()
                          e.currentTarget.closest("[role=menu]")?.querySelector<HTMLElement>("[role=menuitem]")?.focus()
                        } else if (e.key !== "Escape" && e.key !== "Tab") e.stopPropagation()
                      }}
                      className="h-8 w-full rounded-md border border-border bg-background px-2 text-xs text-foreground outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
                    />
                  </div>
                )}
                {listed.length === 0 && <div className="px-2 py-1.5 text-xs text-muted-foreground">No backend matches “{q}”.</div>}
                {listed.map((b) => (
                  <DropdownMenuItem key={b.id} title={b.id} onSelect={() => !b.on && onPick(b)} onFocus={() => setHover(b)} onBlur={() => setHover(null)}>
                    <StateDot kind={b.look.kind} className="size-[7px]" />
                    <span className={cn("truncate", b.on && "font-medium")}>{b.own ? `${slugOf(b.id)} (its own)` : b.label}</span>
                    {b.look.kind !== "running" && <span className="ml-auto shrink-0 text-xs text-muted-foreground">{b.look.word}</span>}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          {shown && (
            <span aria-live="polite" className="text-xs text-muted-foreground">
              {backendNote(shown, slugOf(info.id), wakeSeconds(shown.id))}
            </span>
          )}
        </div>
      )}
      {stale && active && (
        <div className="text-xs text-red-700 dark:text-red-300">
          {`This tab sends ${active.name}: ${active.value}, but that rule is gone. `}
          <button type="button" className="font-semibold underline" onClick={onClearStale}>
            Stop sending it
          </button>
        </div>
      )}
    </section>
  )
}

import type { ListRow } from "./logic"
import { StateDot } from "@/components/app/state"
import { cn } from "@/lib/utils"
import { slugOf } from "./logic"

interface Props {
  rows: ListRow[]
  total: number
  tabProject?: string
  busy: Set<string>
  onOpen: (id: string) => void
  onAction: (id: string, action: NonNullable<ListRow["action"]>) => void
  onAll: () => void
}

const label = { sleep: "Sleep", wake: "Wake", start: "Start" } as const

/** A few previews (this tab's project first, failing first); the row opens its page in the dashboard. */
export function ShortList({ rows, total, tabProject, busy, onOpen, onAction, onAll }: Props) {
  if (total === 0) {
    return (
      <main className="grow px-4 py-5 text-[13px] text-muted-foreground">
        No previews yet. Run <code className="font-mono text-foreground">alm pv up</code> in a checkout with a manifest.
      </main>
    )
  }
  return (
    <main className="flex grow flex-col gap-0.5 overflow-y-auto px-1.5 py-2">
      {rows.map((r, i) => {
        const head = i === 0 || rows[i - 1].row.project !== r.row.project
        const working = busy.has(r.row.id)
        return (
          <div key={r.row.id}>
            {head && (
              <div className="flex items-center px-2 pt-1 pb-1">
                <span className="grow text-[11px] font-bold tracking-[0.06em] text-muted-foreground uppercase">{r.row.project}</span>
                {r.row.project === tabProject && <span className="text-[11px] text-muted-foreground">this tab's project</span>}
              </div>
            )}
            <div className="flex items-center gap-1.5 rounded-[10px]">
              <button
                onClick={() => onOpen(r.row.id)}
                aria-label={`${slugOf(r.row.id)}, ${r.look.word}: open in the dashboard`}
                className="flex min-w-0 grow items-center gap-2.5 rounded-[10px] px-2 py-1.5 text-left outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring/60"
              >
                <StateDot kind={r.look.kind} />
                <span className="flex min-w-0 flex-col">
                  <span className="truncate text-sm font-semibold">{slugOf(r.row.id)}</span>
                  {r.sub && (
                    <span
                      className={cn("truncate text-xs", r.look.kind === "failing" ? "text-red-700 dark:text-red-300" : "text-muted-foreground")}
                      title={r.sub}
                    >
                      {r.sub}
                    </span>
                  )}
                </span>
              </button>
              {r.action && (
                <button
                  disabled={working}
                  onClick={() => onAction(r.row.id, r.action!)}
                  className="mr-1.5 h-[30px] min-w-[60px] shrink-0 rounded-lg border bg-background px-2.5 text-xs font-medium text-foreground/80 hover:bg-muted disabled:opacity-60"
                >
                  {working ? "…" : label[r.action]}
                </button>
              )}
            </div>
          </div>
        )
      })}
      <div className="px-2 py-1">
        <button onClick={onAll} className="text-xs font-medium text-indigo-700 hover:underline dark:text-indigo-300">
          All {total} previews →
        </button>
      </div>
    </main>
  )
}

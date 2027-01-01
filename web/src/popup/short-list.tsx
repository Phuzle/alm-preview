import type { ListRow } from "./logic"
import { Pill } from "@/components/app/parts"
import { StateDot } from "@/components/app/state"

interface Props {
  rows: ListRow[]
  total: number
  busy: Set<string>
  onOpen: (id: string) => void
  onAction: (id: string, action: NonNullable<ListRow["action"]>) => void
  onAll: () => void
}

const label = { sleep: ["Sleep", "Sleeping…"], wake: ["Wake", "Waking…"], start: ["Start", "Starting…"], restart: ["Restart", "Restarting…"] } as const

/** Up to four other previews (this tab's project first, broken first), one
 * action each; a row's name opens its page in the dashboard. */
export function ShortList({ rows, total, busy, onOpen, onAction, onAll }: Props) {
  if (total === 0) {
    return (
      <p className="m-0 px-1 text-[13px] text-muted-foreground">
        No previews yet. Run <code className="font-mono text-foreground">alm pv up</code> in a checkout with a manifest.
      </p>
    )
  }
  return (
    <section aria-label="Previews" className="flex flex-col">
      <div className="flex items-center px-1 pb-1.5">
        <span className="grow text-xs text-subtle">Previews</span>
        <button type="button" className="link text-xs" onClick={onAll}>
          All {total}
        </button>
      </div>
      {rows.length > 0 && (
        <div className="glass flex flex-col py-1">
          {rows.map((r) => {
            const working = busy.has(r.row.id)
            return (
              <div key={r.row.id} className="flex min-h-11 items-center gap-2.5 px-3">
                <StateDot kind={r.look.kind} className="size-2" />
                <button
                  type="button"
                  onClick={() => onOpen(r.row.id)}
                  aria-label={`${r.row.id}, ${r.look.word}: open in the dashboard`}
                  title={r.sub ? `${r.row.id} · ${r.sub}` : r.row.id}
                  className="min-w-0 grow truncate rounded text-left text-[13px] outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/60"
                >
                  {r.row.id}
                </button>
                {r.look.kind === "failing" && <Pill tone="bad">Broken</Pill>}
                {r.action && (
                  <button type="button" className="btn h-7 shrink-0 px-2.5 text-xs" disabled={working} onClick={() => onAction(r.row.id, r.action!)}>
                    {label[r.action][working ? 1 : 0]}
                  </button>
                )}
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}

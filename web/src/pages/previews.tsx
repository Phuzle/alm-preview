import { AlertTriangle, ExternalLink } from "lucide-react"
import { useMemo } from "react"
import { Link } from "@/components/app/router"
import { StateBadge, StateDot } from "@/components/app/state"
import { Skeleton } from "@/components/ui/skeleton"
import { pagePath } from "@/lib/api"
import type { Snapshot } from "@/lib/api-types"
import { groupPreviews, tildify, type Card } from "@/lib/group"
import { useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { filters, type Filter } from "@/lib/states"
import { cn } from "@/lib/utils"

const filterLabel: Record<Filter, string> = { all: "All", running: "Running", asleep: "Asleep", failing: "Failing", stopped: "Stopped" }

function PreviewCard({ card }: { card: Card }) {
  const { row, slug, look } = card
  const meta = [row.branch, row.commit].filter(Boolean).join(" · ")
  const urls = Object.keys(row.urls ?? {}).length
  return (
    <Link
      to={pagePath(row.id)}
      className={cn(
        "flex flex-col gap-2.5 rounded-xl border bg-card p-3.5 text-inherit no-underline transition-colors hover:border-zinc-400 dark:hover:border-zinc-600",
        look.kind === "failing" && "border-red-300 dark:border-red-900",
      )}
    >
      <div className="flex items-center gap-2">
        <StateDot kind={look.kind} />
        <strong className="min-w-0 grow truncate text-[15px]">{slug}</strong>
        {row.current && (
          <span className="rounded-full bg-indigo-100 px-2 text-[11px] font-semibold text-indigo-700 dark:bg-indigo-900/60 dark:text-indigo-200">current</span>
        )}
        <StateBadge look={look} />
      </div>
      <span className="truncate font-mono text-[11px] text-muted-foreground">{meta || "no branch"}</span>
      <div className="flex gap-3.5 text-xs text-muted-foreground">
        <span>{urls === 1 ? "1 service" : `${urls} services`}</span>
        {row.memory && <span>{row.memory}</span>}
        {row.folder_missing && <span className="text-amber-700 dark:text-amber-300">folder gone</span>}
        {look.detail && look.kind !== "unknown" && <span className="truncate">{look.detail}</span>}
      </div>
    </Link>
  )
}

export default function PreviewsPage() {
  const { search, setParams } = useRouter()
  const list = useApi<Snapshot>("/api/previews")
  const filter = (filters as readonly string[]).includes(search.get("f") ?? "") ? (search.get("f") as Filter) : "all"
  const q = search.get("q") ?? ""
  const rows = list.data?.previews
  const groups = useMemo(() => groupPreviews(rows ?? [], { filter, q, unknown: list.isError }), [rows, filter, q, list.isError])

  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="mr-2 text-[15px] font-semibold">All previews</h1>
        <div role="group" aria-label="Filter by state" className="flex flex-wrap gap-2">
          {filters.map((f) => (
            <button
              key={f}
              type="button"
              aria-pressed={filter === f}
              onClick={() => setParams({ f: f === "all" ? null : f })}
              className={cn(
                "h-7 rounded-full border px-3 text-xs font-medium text-muted-foreground hover:text-foreground",
                filter === f && "border-foreground bg-foreground text-background hover:text-background",
              )}
            >
              {filterLabel[f]}
            </button>
          ))}
        </div>
        <span className="grow" />
        <span className="text-xs text-muted-foreground">Failing first</span>
      </div>

      {list.isError && (
        <div
          role="alert"
          className="flex items-start gap-3 rounded-xl border border-amber-300 bg-amber-50 p-4 text-sm text-amber-900 dark:border-amber-900/70 dark:bg-amber-950/30 dark:text-amber-200"
        >
          <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <div>
            <p className="font-medium">
              {list.error.status === 0 ? "The API doesn't answer, so states are not known." : "Docker doesn't answer, so states are not known."}
            </p>
            <p className="mt-1 text-amber-800 dark:text-amber-300/80">
              {list.error.status === 0 ? "Is the plugin's service running? `alm plugins ls` shows it." : list.error.message}
              {rows ? " The list below is from the last time it answered." : ""}
            </p>
          </div>
        </div>
      )}

      {list.isPending && (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-3">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-[104px] rounded-xl" />
          ))}
        </div>
      )}

      {rows && rows.length === 0 && (
        <div className="rounded-xl border border-dashed p-8 text-center text-sm text-muted-foreground">
          No previews yet. In a checkout with a manifest, run <code className="rounded bg-muted px-1.5 py-0.5 font-mono">alm pv up</code>.
        </div>
      )}
      {rows && rows.length > 0 && groups.length === 0 && (
        <div className="rounded-xl border border-dashed p-8 text-center text-sm text-muted-foreground">
          No preview matches{q ? ` “${q}”` : ""} with this filter.
        </div>
      )}

      {groups.map((g) => (
        <section key={g.project} aria-labelledby={`g-${g.project}`} className="flex flex-col gap-2.5">
          <div className="flex items-baseline gap-2">
            <h2 id={`g-${g.project}`} className="text-xs font-bold tracking-wider text-muted-foreground uppercase">
              {g.project}
            </h2>
            <span className="truncate text-xs text-muted-foreground/80">{tildify(g.dir)}</span>
            {g.failing > 0 && <span className="text-xs text-red-700 dark:text-red-300">{g.failing} failing</span>}
          </div>
          <div className="grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-3">
            {g.cards.map((c) => (
              <PreviewCard key={c.row.id} card={c} />
            ))}
          </div>
        </section>
      ))}
      {rows && rows.length > 0 && (
        <p className="mt-2 flex items-center gap-1.5 text-xs text-muted-foreground">
          <ExternalLink className="size-3" aria-hidden="true" /> A preview's page has its services, logs and settings.
        </p>
      )}
    </>
  )
}

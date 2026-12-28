import { AlertTriangle, ExternalLink, MoreHorizontal, RotateCcw, ScrollText, Square, Sun, Trash2, Moon } from "lucide-react"
import { useMemo } from "react"
import { DataTable, RowHead, RowLink, RowTrouble, Td, Th, Tr } from "@/components/app/data-table"
import { IconButton, PageHeader, RefPill, StatePill, Tag } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Skeleton } from "@/components/ui/skeleton"
import { pagePath } from "@/lib/api"
import type { SharedService, Snapshot } from "@/lib/api-types"
import { groupPreviews, totalMemory, type Card } from "@/lib/group"
import { useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { sharing } from "@/lib/shared"
import { filters, parseFilter, type Filter } from "@/lib/states"
import { usePreviewAction } from "@/lib/use-preview-action"
import { cn } from "@/lib/utils"

const filterLabel: Record<Filter, string> = { all: "All", running: "Running", asleep: "Asleep", broken: "Broken" }

function filterHref(f: Filter, q: string): string {
  const p = new URLSearchParams()
  if (f !== "all") p.set("f", f)
  if (q) p.set("q", q)
  const s = p.toString()
  return s ? `/?${s}` : "/"
}

type Run = ReturnType<typeof usePreviewAction>

function RowActions({ card, act }: { card: Card; act: Run }) {
  const { row, look } = card
  const id = row.id
  const busy = act.busy.startsWith(`${id} `)
  const asleep = look.kind === "asleep"
  const stopped = look.kind === "stopped" || look.kind === "down"
  return (
    <div className="inline-flex items-center justify-end gap-0.5">
      {asleep ? (
        <IconButton label="Wake" disabled={busy} onClick={() => act.run(id, "wake", "Waking")}>
          <Sun />
        </IconButton>
      ) : (
        <IconButton
          label="Open its address"
          disabledWhy={!row.url ? "No public address" : stopped ? "Not running" : undefined}
          onClick={() => window.open(row.url, "_blank", "noopener")}
        >
          <ExternalLink />
        </IconButton>
      )}
      <Link
        to={pagePath(id, "logs")}
        aria-label="Logs"
        title="Logs"
        className="inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7 hover:text-foreground [&_svg]:size-4"
      >
        <ScrollText />
      </Link>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={`More for ${id}`}
            disabled={busy}
            className="inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none disabled:opacity-40 [&_svg]:size-4"
          >
            <MoreHorizontal />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {asleep || stopped ? (
            <DropdownMenuItem onSelect={() => act.run(id, asleep ? "wake" : "start", asleep ? "Waking" : "Starting")}>
              <Sun /> {asleep ? "Wake" : "Start"}
            </DropdownMenuItem>
          ) : (
            <>
              <DropdownMenuItem onSelect={() => act.run(id, "restart", "Restarting")}>
                <RotateCcw /> Restart
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => act.run(id, "sleep", "Putting to sleep")}>
                <Moon /> Sleep
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => act.run(id, "stop", "Stopping")}>
                <Square /> Stop
              </DropdownMenuItem>
            </>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem asChild className="text-red-700 focus:text-red-700 dark:text-red-300 dark:focus:text-red-300">
            <Link to={`${pagePath(id)}/remove`}>
              <Trash2 /> Remove…
            </Link>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

function Uses({ id, uses, provides }: { id: string; uses: string[] | undefined; provides: number | undefined }) {
  if (uses && uses.length > 0)
    return (
      <span className="inline-flex flex-wrap gap-1.5">
        {uses.map((p) => (
          <RefPill key={p} to={pagePath(p)}>
            {p}
          </RefPill>
        ))}
      </span>
    )
  if (provides) return <span className="text-muted-foreground">provides {provides}</span>
  return (
    <span className="text-muted-foreground" aria-label={`${id} uses no shared services`}>
      —
    </span>
  )
}

export default function PreviewsPage() {
  const { search } = useRouter()
  const list = useApi<Snapshot>("/api/previews")
  // Memory comes in its own answer: the plain list never waits for docker stats.
  const mem = useApi<Snapshot>("/api/previews?memory=1")
  const shared = useApi<SharedService[]>("/api/shared")
  const act = usePreviewAction()
  const filter = parseFilter(search.get("f"))
  const q = search.get("q") ?? ""
  const memory = useMemo(() => new Map((mem.data?.previews ?? []).map((r) => [r.id, r.memory])), [mem.data])
  const rows = useMemo(() => list.data?.previews?.map((r) => ({ ...r, memory: r.memory ?? memory.get(r.id) })), [list.data, memory])
  const groups = useMemo(() => groupPreviews(rows ?? [], { filter, q, unknown: list.isError }), [rows, filter, q, list.isError])
  const { uses, provides } = useMemo(() => sharing(shared.data), [shared.data])
  const total = rows ? totalMemory(rows) : ""
  const n = rows?.length ?? 0

  return (
    <>
      <PageHeader
        title="Previews"
        meta={rows ? [n === 1 ? "1 preview" : `${n} previews`, total].filter(Boolean).join(" · ") : undefined}
        actions={
          <nav aria-label="Filter by state" className="well">
            {filters.map((f) => (
              <Link key={f} to={filterHref(f, q)} aria-current={filter === f ? "page" : undefined} className="seg">
                {filterLabel[f]}
              </Link>
            ))}
          </nav>
        }
      />

      {q && (
        <p className="-mt-5 px-1 text-sm text-muted-foreground">
          Showing previews matching “{q}”.{" "}
          <Link to={filterHref(filter, "")} className="link">
            Show all
          </Link>
        </p>
      )}

      {list.isError && (
        <div role="alert" className="glass flex items-start gap-3 border-amber-400/30 p-5 text-sm">
          <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-300" aria-hidden="true" />
          <div>
            <p className="font-medium">
              {list.error.status === 0 ? "The API doesn't answer, so states are not known." : "Docker doesn't answer, so states are not known."}
            </p>
            <p className="mt-1 text-muted-foreground">
              {list.error.status === 0 ? "Is the plugin's service running? `alm plugins ls` shows it." : list.error.message}
              {rows ? " The list below is from the last time it answered." : ""}
            </p>
          </div>
        </div>
      )}

      {list.isPending && (
        <div className="flex flex-col gap-3.5" aria-busy="true" aria-label="Loading previews">
          <Skeleton className="h-5 w-32 rounded-md" />
          <Skeleton className="h-[236px] rounded-[18px]" />
        </div>
      )}

      {rows && rows.length === 0 && (
        <div className="glass p-10 text-center text-sm text-muted-foreground">
          No previews yet. In a checkout with a manifest, run <code className="rounded bg-muted px-1.5 py-0.5 font-mono">alm pv up</code>.
        </div>
      )}
      {rows && rows.length > 0 && groups.length === 0 && (
        <div className="glass p-10 text-center text-sm text-muted-foreground">
          No preview {q ? `matches “${q}”` : "is"} {filter === "all" ? "" : filterLabel[filter].toLowerCase()} right now.{" "}
          <Link to="/" className="link">
            Show all
          </Link>
        </div>
      )}

      {groups.map((g) => (
        <section key={g.project} aria-labelledby={`g-${g.project}`} className="flex flex-col gap-3.5">
          <div className="flex items-baseline gap-3 px-1">
            <h2 id={`g-${g.project}`} className="m-0 text-[15px] font-medium">
              <Link to={filterHref(filter, g.project)} className="text-foreground no-underline hover:underline">
                {g.project}
              </Link>
            </h2>
            <span className="text-sm text-muted-foreground">{g.cards.length === 1 ? "1 preview" : `${g.cards.length} previews`}</span>
          </div>
          <DataTable label={`${g.project} previews`}>
            <thead>
              <tr>
                <Th width="34%">Preview</Th>
                <Th width="15%">State</Th>
                <Th width="12%">Services</Th>
                <Th width="17%">Uses</Th>
                <Th width="10%" align="right">
                  Memory
                </Th>
                <Th width="12%" align="right" />
              </tr>
            </thead>
            <tbody>
              {g.cards.map((c) => (
                <Tr key={c.row.id} to={pagePath(c.row.id)} open={c.row.url || undefined}>
                  <RowHead>
                    <RowLink to={pagePath(c.row.id)}>{c.slug}</RowLink>
                    {c.row.current && (
                      <span className="ml-2 align-middle">
                        <Tag>current</Tag>
                      </span>
                    )}
                    {c.look.kind === "failing" && (c.row.trouble || c.look.detail) && <RowTrouble>{c.row.trouble || c.look.detail}</RowTrouble>}
                    {c.row.folder_missing && <div className="mt-0.5 text-xs text-amber-700 dark:text-amber-300">folder gone</div>}
                  </RowHead>
                  <Td>
                    <StatePill state={list.isError ? "" : c.row.state} />
                  </Td>
                  <Td muted className="tabular-nums">
                    {c.row.services_total > 0 ? `${c.row.services_up} / ${c.row.services_total}` : "—"}
                  </Td>
                  <Td>
                    <Uses id={c.row.id} uses={uses.get(c.row.id)} provides={provides.get(c.row.id)} />
                  </Td>
                  <Td align="right" mono className={cn(!c.row.memory && "text-muted-foreground")}>
                    {c.row.memory ? c.row.memory.replace(/(\d)([KMGT]?i?B)$/, "$1 $2") : ""}
                  </Td>
                  <Td align="right">
                    <RowActions card={c} act={act} />
                  </Td>
                </Tr>
              ))}
            </tbody>
          </DataTable>
        </section>
      ))}
    </>
  )
}

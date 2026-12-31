import { Search } from "lucide-react"
import { DataTable, RowHead, RowLink, RowTrouble, Td, Th, Tr } from "@/components/app/data-table"
import { DeleteData } from "@/components/app/delete-data"
import { PageHeader, Panel, Pill, RefPill, Tag } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { Skeleton } from "@/components/ui/skeleton"
import { pagePath } from "@/lib/api"
import type { Snapshot } from "@/lib/api-types"
import { since } from "@/lib/preview-page"
import { useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { sharedServicePath } from "@/lib/shared"
import {
  byOwner,
  byPlace,
  deleteBlock,
  kindOf,
  narrowStores,
  orphan,
  orphanWhy,
  removalWord,
  sizeText,
  statesOf,
  storePath,
  totals,
  type Store,
  type StoreGroup,
  type StoreList,
} from "@/lib/stores"
import { cn } from "@/lib/utils"

type View = "owner" | "place"

/** Every store across previews: by preview, or by where it lives. */
export default function DataPage() {
  const { search, setParams } = useRouter()
  // Until Docker's volumes have been read, look again every few seconds.
  const list = useApi<StoreList>("/api/data", { refetchEvery: (d) => (d && !d.sized_at ? 3000 : false) })
  const view: View = search.get("view") === "place" ? "place" : "owner"
  const q = search.get("q") ?? ""
  const all = list.data?.stores ?? []
  const stores = narrowStores(all, q)
  const t = totals(all)
  const groups = view === "owner" ? byOwner(stores) : byPlace(stores)
  const states = statesOf(useApi<Snapshot>("/api/previews").data?.previews ?? undefined)

  return (
    <>
      <PageHeader
        title="Data"
        meta={
          list.data ? [`${t.count} stores`, t.size !== undefined && sizeText(t.size), sizedText(list.data.sized_at)].filter(Boolean).join(" · ") : undefined
        }
        pill={t.orphans > 0 ? <Pill tone="warn">{`${t.orphans} nobody's · ${sizeText(t.orphanSize)}`}</Pill> : undefined}
      />
      <div className="-mt-3 flex flex-wrap items-center gap-3">
        <div role="radiogroup" aria-label="Group by" className="well flex">
          {(
            [
              ["owner", "By preview"],
              ["place", "By where it lives"],
            ] as const
          ).map(([v, label]) => (
            <button
              key={v}
              type="button"
              role="radio"
              aria-checked={view === v}
              className="seg"
              onClick={() => setParams({ view: v === "owner" ? null : v }, { replace: true })}
            >
              {label}
            </button>
          ))}
        </div>
        <label className="relative w-full max-w-[280px] min-w-0 sm:ml-auto sm:w-auto">
          <Search aria-hidden="true" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <input
            type="search"
            aria-label="Filter stores"
            placeholder="Filter stores"
            value={q}
            onChange={(e) => setParams({ q: e.target.value || null }, { replace: true })}
            className="h-9 w-full rounded-lg border bg-background pr-3 pl-9 text-[13px] outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
          />
        </label>
      </div>

      {list.isPending ? (
        <Skeleton className="h-72 rounded-[14px]" />
      ) : list.isError ? (
        <Panel role="alert" className="px-5 py-4 text-sm text-red-800 dark:text-red-200">
          Stores aren't known: {list.error.message}
        </Panel>
      ) : groups.length === 0 ? (
        <Panel className="px-5 py-8 text-center text-sm text-muted-foreground">
          {q ? (
            <>
              Nothing matches “{q}”.{" "}
              <button type="button" className="link" onClick={() => setParams({ q: null })}>
                Show all
              </button>
            </>
          ) : (
            "No previews keep data yet."
          )}
        </Panel>
      ) : (
        groups.map((g) => <Group key={g.key} g={g} view={view} states={states} />)
      )}
    </>
  )
}

/** "sizes from 3 min ago", or that they're being read. */
function sizedText(at?: string): string {
  if (!at) return "reading sizes…"
  const s = since(at)
  return s === "just now" ? "sizes read just now" : `sizes from ${s} ago`
}

function GroupTitle({ g, view }: { g: StoreGroup; view: View }) {
  if (view === "owner" && g.key)
    return (
      <span className="flex items-center gap-2">
        <RefPill to={pagePath(g.key)}>{g.title}</RefPill>
        {g.ownerDown && <Tag>removed, data kept</Tag>}
      </span>
    )
  if (view === "place" && g.provider && g.service) {
    return (
      <span className="flex items-center gap-2">
        <span className="text-foreground">{g.service}</span>
        <span>{kindOf(g.stores[0]).split(" ")[0]} on</span>
        {g.providerGone ? <span>{g.provider} (gone)</span> : <RefPill to={sharedServicePath(g.provider, g.service)}>{g.provider}</RefPill>}
      </span>
    )
  }
  return <span>{g.title}</span>
}

function Group({ g, view, states }: { g: StoreGroup; view: View; states?: Record<string, string> }) {
  const nobody = view === "owner" && !g.key
  return (
    <section aria-label={g.title} className="flex flex-col gap-3.5">
      <div className="flex items-center gap-3 px-1">
        <h2 className="m-0 flex min-w-0 items-center gap-2.5 text-[13px] font-medium text-muted-foreground">
          {nobody ? <Pill tone="warn">Nobody's</Pill> : <GroupTitle g={g} view={view} />}
        </h2>
        <span className="ml-auto shrink-0 text-[13px] text-muted-foreground">
          {g.stores.length} · {sizeText(g.size)}
        </span>
      </div>
      <DataTable label={g.title} minWidth={720}>
        <thead>
          <tr>
            <Th width="27%">Store</Th>
            {view === "owner" && <Th width="18%">Kind</Th>}
            <Th width="22%">{view === "owner" ? "Lives in" : "Belongs to"}</Th>
            <Th width="12%" align="right">
              Size
            </Th>
            <Th width="18%">Remove with data</Th>
            <Th width="56px">
              <span className="sr-only">Delete</span>
            </Th>
          </tr>
        </thead>
        <tbody>
          {g.stores.map((s) => (
            <Row key={s.id} s={s} view={view} states={states} />
          ))}
        </tbody>
      </DataTable>
    </section>
  )
}

function Row({ s, view, states }: { s: Store; view: View; states?: Record<string, string> }) {
  return (
    <Tr to={storePath(s.id)}>
      <RowHead>
        <RowLink to={storePath(s.id)} className="font-mono text-[13.5px] font-normal">
          {s.name}
        </RowLink>
        {orphan(s) && <RowTrouble>{orphanWhy(s)}</RowTrouble>}
        {s.guessed && <span className="block text-xs text-muted-foreground">guessed from consume_env</span>}
      </RowHead>
      {view === "owner" && (
        <Td>
          <Tag>{kindOf(s)}</Tag>
        </Td>
      )}
      <Td>
        {view === "owner" ? (
          s.provider && s.service ? (
            <span className="flex min-w-0 items-center gap-1.5">
              <span className="text-muted-foreground">{s.service} on</span>
              {s.provider_gone ? (
                <span className="truncate text-muted-foreground">{s.provider} (gone)</span>
              ) : (
                <Link to={sharedServicePath(s.provider, s.service)} className="link truncate">
                  {s.provider}
                </Link>
              )}
            </span>
          ) : (
            <span className="text-muted-foreground">Docker</span>
          )
        ) : s.owner ? (
          <Link to={pagePath(s.owner)} className="link truncate">
            {s.owner}
          </Link>
        ) : (
          <span className="text-muted-foreground">nobody</span>
        )}
      </Td>
      <Td mono muted align="right">
        {sizeText(s.size)}
      </Td>
      <Td className={cn((s.removal === "kept" || s.removal === "none") && "text-muted-foreground")}>
        {removalWord(s)}
        {s.purge && <span className="block truncate font-mono text-xs text-muted-foreground">{s.purge}</span>}
      </Td>
      <Td align="right">{s.kind === "volume" && <DeleteData stores={[s]} blocked={deleteBlock(s, s.owner ? states?.[s.owner] : undefined)} />}</Td>
    </Tr>
  )
}

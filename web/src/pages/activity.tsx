import { ChevronRight } from "lucide-react"
import { Fragment, useEffect, type MouseEvent } from "react"
import { DataTable, RowHead, Td, Th } from "@/components/app/data-table"
import { PageHeader, Panel, Pill } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { Skeleton } from "@/components/ui/skeleton"
import type { Activity, ActivityList } from "@/lib/api-types"
import { pagePath } from "@/lib/api"
import { action, ago, choices, filterActivity, isShared, kindLabel, readFilter, took, who } from "@/lib/activity"
import type { Tone } from "@/lib/pill"
import { useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { sharedServicePath } from "@/lib/shared"
import { useNow } from "@/lib/use-now"
import { cn, selectClass } from "@/lib/utils"

const outcomes: Record<string, [Tone, string]> = {
  running: ["warn", "Running"],
  ok: ["ok", "Done"],
  failed: ["bad", "Failed"],
}

/** A preview links to its page; a shared service's action to Shared. */
function Target({ a }: { a: Activity }) {
  if (!a.target) return <span className="text-muted-foreground">—</span>
  const to = isShared(a.kind) ? sharedLink(a.target) : a.target.includes("/") ? pagePath(a.target) : null
  if (!to) return <span className="font-mono text-[12.5px]">{a.target}</span>
  return (
    <Link to={to} className="link truncate">
      {a.target}
    </Link>
  )
}

/** A shared service's action names "provider service" ("sso/main keycloak"). */
function sharedLink(target: string): string {
  const [provider, service] = target.split(" ")
  return provider?.includes("/") && service ? sharedServicePath(provider, service) : "/shared"
}

function Row({ a, now, open, onToggle }: { a: Activity; now: number; open: boolean; onToggle: () => void }) {
  const [tone, word] = outcomes[a.outcome] ?? ["idle", a.outcome]
  const running = a.outcome === "running"
  const when = a.finished ?? a.started
  const onRow = (e: MouseEvent) => {
    if ((e.target as HTMLElement).closest("a, button, input, select") || window.getSelection()?.toString()) return
    onToggle()
  }
  return (
    <Fragment>
      <tr id={`a-${a.id}`} data-nav-row="" onClick={onRow} className={cn("cursor-pointer scroll-mt-24", open && "[&>*]:bg-indigo-500/6")}>
        <RowHead>
          <button
            type="button"
            data-nav-link=""
            aria-expanded={open}
            aria-controls={`a-more-${a.id}`}
            onClick={onToggle}
            className="inline-flex items-center gap-2 rounded-md text-sm whitespace-nowrap text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none"
          >
            <ChevronRight aria-hidden="true" className={cn("size-3.5 text-muted-foreground transition-transform", open && "rotate-90")} />
            <time dateTime={when} title={new Date(when).toLocaleString()}>
              {running ? "now" : ago(when, now)}
            </time>
          </button>
        </RowHead>
        <Td>
          <span title={a.title || undefined}>{action(a)}</span>
        </Td>
        <Td className="max-w-0 truncate">
          <Target a={a} />
        </Td>
        <Td>
          <Pill tone={tone}>{word}</Pill>
        </Td>
        <Td mono muted align="right">
          {took(a, now)}
        </Td>
      </tr>
      {open && (
        <tr id={`a-more-${a.id}`}>
          <td colSpan={5} style={{ height: "auto", padding: 0 }}>
            <div className="sticky left-0 flex max-w-[calc(100vw-2.5rem)] flex-col gap-2 bg-logs px-5 py-3 text-xs sm:max-w-none">
              {running && (
                <p className="m-0 font-mono text-foreground/85" aria-live="polite">
                  {a.progress || "Working…"}
                </p>
              )}
              {a.outcome === "failed" && a.error && <p className="m-0 font-mono break-words text-red-700 dark:text-red-300">{a.error}</p>}
              {a.outcome === "ok" && <p className="m-0 break-words text-foreground/85">{a.message || "It finished without a message."}</p>}
              <p className="m-0 text-muted-foreground">
                Started {new Date(a.started).toLocaleString()} {who(a.who)}
                {a.title ? ` · ${a.title}` : ""}
              </p>
            </div>
          </td>
        </tr>
      )}
    </Fragment>
  )
}

function Filters({ entries }: { entries: Activity[] | undefined }) {
  const { search, setParams } = useRouter()
  const f = readFilter(search)
  const { kinds, previews } = choices(entries)
  // A value in the URL that the log no longer holds still shows as chosen.
  if (f.kind && !kinds.includes(f.kind)) kinds.push(f.kind)
  if (f.preview && !previews.includes(f.preview)) previews.push(f.preview)
  return (
    <div className="flex flex-wrap items-center gap-2.5">
      <select aria-label="Kind" value={f.kind} onChange={(e) => setParams({ kind: e.target.value || null, a: null })} className={selectClass}>
        <option value="">All kinds</option>
        {kinds.map((k) => (
          <option key={k} value={k}>
            {kindLabel(k)}
          </option>
        ))}
      </select>
      <select
        aria-label="Preview"
        value={f.preview}
        onChange={(e) => setParams({ preview: e.target.value || null, a: null })}
        className={cn(selectClass, "max-w-[240px]")}
      >
        <option value="">All previews</option>
        {previews.map((p) => (
          <option key={p} value={p}>
            {p}
          </option>
        ))}
      </select>
      <label className="flex h-9 items-center gap-2 px-1 text-[13px] text-muted-foreground">
        <input
          type="checkbox"
          checked={f.failed}
          onChange={(e) => setParams({ failed: e.target.checked ? "1" : null, a: null })}
          className="accent-indigo-500"
        />
        Failed only
      </label>
    </div>
  )
}

export default function ActivityPage() {
  const { search, setParams } = useRouter()
  const list = useApi<ActivityList>("/api/activity")
  const f = readFilter(search)
  const rows = filterActivity(list.data?.entries, f)
  const running = (list.data?.entries ?? []).some((a) => a.outcome === "running")
  const now = useNow(running)
  const open = search.get("a")
  const filtered = !!(f.kind || f.preview || f.failed)
  const total = list.data?.entries?.length ?? 0

  // A link to an entry (the activity pill) scrolls to it once it's there.
  const ready = !!list.data
  useEffect(() => {
    if (open && ready) document.getElementById(`a-${open}`)?.scrollIntoView({ block: "center" })
  }, [open, ready])

  return (
    <div className="flex flex-col gap-7">
      <PageHeader title="Activity" meta={ready ? (total ? `${total} since the service started` : "Nothing since the service started") : undefined} />
      <Filters entries={list.data?.entries ?? undefined} />
      {list.isPending ? (
        <Skeleton className="h-64 rounded-[14px]" />
      ) : list.isError ? (
        <Panel role="alert" className="px-5 py-4 text-sm text-red-800 dark:text-red-200">
          Activity isn't known: {list.error.message}
        </Panel>
      ) : rows.length === 0 ? (
        <Panel className="px-5 py-8 text-center text-sm text-muted-foreground">
          {filtered ? (
            <>
              Nothing matches.{" "}
              <button type="button" className="link" onClick={() => setParams({ kind: null, preview: null, failed: null, a: null })}>
                Show all
              </button>
            </>
          ) : (
            "No actions since the service started."
          )}
        </Panel>
      ) : (
        <DataTable label="Activity" minWidth={640}>
          <thead>
            <tr>
              <Th width="15%">When</Th>
              <Th width="27%">What</Th>
              <Th width="30%">Preview</Th>
              <Th width="14%">Result</Th>
              <Th width="14%" align="right">
                Took
              </Th>
            </tr>
          </thead>
          <tbody>
            {rows.map((a) => (
              <Row key={a.id} a={a} now={now} open={open === a.id} onToggle={() => setParams({ a: open === a.id ? null : a.id })} />
            ))}
          </tbody>
        </DataTable>
      )}
    </div>
  )
}

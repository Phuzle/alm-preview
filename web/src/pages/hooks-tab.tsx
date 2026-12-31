import { ChevronRight } from "lucide-react"
import { Fragment, useEffect, type MouseEvent } from "react"
import { DataTable, RowHead, Td, Th } from "@/components/app/data-table"
import { Panel, Pill, Section } from "@/components/app/parts"
import { RerunHook } from "@/components/app/rerun-hook"
import { Link } from "@/components/app/router"
import { pagePath } from "@/lib/api"
import type { HookRun, Status } from "@/lib/api-types"
import { batchOf, batchResult, batches, durationText, ownerWhy, rerunTitle, rerunWhy, resultOf, runsByHook, whenItRuns, type Batch } from "@/lib/hook-runs"
import { since } from "@/lib/preview-page"
import { useRouter } from "@/lib/router-context"
import { cn } from "@/lib/utils"

/** A preview's hooks: for each, its command and its last runs; a row opens
 * to the run's output. The open run is ?run=ID, so a link can show it. The
 * runs one attach made for one consumer share a row, naming it once. */
export function HooksTab({ st }: { st: Status }) {
  const { search, setParams } = useRouter()
  const open = search.get("run")
  const groups = runsByHook(st.hooks, st.hook_runs)

  // A link to a run scrolls to it once it's there.
  useEffect(() => {
    if (open) document.getElementById(`run-${open}`)?.scrollIntoView({ block: "center" })
  }, [open])

  if (groups.length === 0) return <Panel className="p-6 text-sm text-muted-foreground">Its manifest has no hooks.</Panel>
  const toggle = (id: string) => setParams({ run: open === id ? null : id })

  return (
    <div className="flex flex-col gap-9">
      {groups.map((g) => {
        const rows = batches(g.runs)
        const openRow = batchOf(rows, open)?.id
        return (
          <Section
            key={g.hook}
            title={g.hook}
            count={rows.length || undefined}
            actions={
              g.run ? (
                <span className="max-w-[420px] truncate font-mono text-xs text-muted-foreground" title={g.run}>
                  {g.run}
                </span>
              ) : (
                <span className="text-xs text-muted-foreground">no longer in the manifest</span>
              )
            }
          >
            {g.runs.length === 0 ? (
              <Panel className="px-5 py-4 text-sm text-muted-foreground">No runs kept yet. {whenItRuns(g.hook)}</Panel>
            ) : (
              <DataTable label={`${g.hook} runs`} size="sm" minWidth={660}>
                <thead>
                  <tr>
                    <Th width="24%">When</Th>
                    <Th width="34%">For</Th>
                    <Th width="18%">Result</Th>
                    <Th width="14%">Took</Th>
                    <Th width="10%">
                      <span className="sr-only">Run again</span>
                    </Th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((b) => (
                    <RunRow
                      key={b.id}
                      owner={st.id}
                      ownerNot={ownerWhy(st.id, st.state)}
                      b={b}
                      open={openRow === b.id}
                      picked={open}
                      onToggle={() => toggle(b.id)}
                    />
                  ))}
                </tbody>
              </DataTable>
            )}
          </Section>
        )
      })}
    </div>
  )
}

function RunRow({
  owner,
  ownerNot,
  b,
  open,
  picked,
  onToggle,
}: {
  owner: string
  ownerNot: string
  b: Batch
  open: boolean
  picked: string | null
  onToggle: () => void
}) {
  const r = b.runs[0]
  const many = b.runs.length > 1
  const res = batchResult(b)
  const ago = since(b.started)
  const took = b.runs.reduce((n, x) => n + x.duration_ms, 0)
  // The failed runs in the row that can run again: on_create, on_attach.
  const again = b.runs.filter((x) => rerunWhy(x) === "").map((x) => x.id)
  const onRow = (e: MouseEvent) => {
    if ((e.target as HTMLElement).closest("a, button") || window.getSelection()?.toString()) return
    onToggle()
  }
  return (
    <Fragment>
      <tr id={many ? `batch-${b.id}` : `run-${b.id}`} data-nav-row="" onClick={onRow} className={cn("cursor-pointer", open && "[&>*]:bg-indigo-500/6")}>
        <RowHead>
          <button
            type="button"
            data-nav-link=""
            aria-expanded={open}
            aria-controls={`out-${b.id}`}
            onClick={onToggle}
            className="inline-flex items-center gap-2 rounded-md text-sm text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none"
          >
            <ChevronRight aria-hidden="true" className={cn("size-3.5 text-muted-foreground transition-transform", open && "rotate-90")} />
            <time dateTime={r.started} title={new Date(r.started).toLocaleString()}>
              {ago === "just now" ? ago : `${ago} ago`}
            </time>
          </button>
        </RowHead>
        <Td>
          {r.for ? (
            <span className="inline-flex min-w-0 items-center gap-1.5">
              <Link to={pagePath(r.for)} className="link truncate">
                {r.for}
              </Link>
              {many ? (
                <span className="truncate text-muted-foreground">· {b.runs.length} services</span>
              ) : (
                r.service && <span className="truncate text-muted-foreground">· {r.service}</span>
              )}
            </span>
          ) : (
            <span className="text-muted-foreground">this preview</span>
          )}
        </Td>
        <Td>
          <Pill tone={res.tone} title={(!many && r.error) || undefined}>
            {res.word}
          </Pill>
        </Td>
        <Td mono muted>
          {durationText(took)}
        </Td>
        <Td align="right">
          {again.length > 0 && (
            <RerunHook
              owner={owner}
              runs={again}
              what={b.runs.length > 1 ? `${r.hook} for ${r.for}` : rerunTitle(owner, r)}
              look="icon"
              disabledWhy={ownerNot || undefined}
            />
          )}
        </Td>
      </tr>
      {open && (
        <tr id={`out-${b.id}`}>
          <td colSpan={5} style={{ height: "auto", padding: 0 }}>
            <div className="sticky left-0 flex max-w-[calc(100vw-2.5rem)] flex-col gap-4 bg-logs px-5 py-3 sm:max-w-none">
              {b.runs.map((x) => (
                <RunOutput key={x.id} r={x} titled={many} picked={picked === x.id && picked !== b.id} />
              ))}
            </div>
          </td>
        </tr>
      )}
    </Fragment>
  )
}

/** One run's error and output; in a batch, under its service's name. */
function RunOutput({ r, titled, picked }: { r: HookRun; titled: boolean; picked: boolean }) {
  const res = resultOf(r)
  return (
    <div id={titled ? `run-${r.id}` : undefined} className={cn(titled && picked && "-mx-2 rounded-lg bg-indigo-500/8 px-2 py-1.5")}>
      {titled && (
        <p className="m-0 mb-1.5 flex items-center gap-2 text-xs">
          <span className="font-medium text-foreground">{r.service}</span>
          <Pill tone={res.tone}>{res.word}</Pill>
          <span className="font-mono text-muted-foreground">{durationText(r.duration_ms)}</span>
        </p>
      )}
      {r.error && <p className="m-0 mb-2 text-xs text-red-700 dark:text-red-300">{r.error}</p>}
      {r.output ? (
        <pre
          aria-label={`Output of ${r.hook}${titled ? ` for ${r.service}` : ""}`}
          className="m-0 max-h-[320px] overflow-auto font-mono text-xs leading-[1.7] whitespace-pre-wrap text-foreground/85"
        >
          {r.output}
        </pre>
      ) : (
        <p className="m-0 text-xs text-muted-foreground">It wrote nothing.</p>
      )}
    </div>
  )
}

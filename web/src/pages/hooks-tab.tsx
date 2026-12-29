import { ChevronRight } from "lucide-react"
import { Fragment, useEffect, type MouseEvent } from "react"
import { DataTable, RowHead, Td, Th } from "@/components/app/data-table"
import { Panel, Pill, Section } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { pagePath } from "@/lib/api"
import type { HookRun, Status } from "@/lib/api-types"
import { durationText, resultOf, runsByHook, whenItRuns } from "@/lib/hook-runs"
import { since } from "@/lib/preview-page"
import { useRouter } from "@/lib/router-context"
import { cn } from "@/lib/utils"

/** A preview's hooks: for each, its command and its last runs; a row opens
 * to the run's output. The open run is ?run=ID, so a link can show it. */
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
      {groups.map((g) => (
        <Section
          key={g.hook}
          title={g.hook}
          count={g.runs.length || undefined}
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
            <DataTable label={`${g.hook} runs`} size="sm" minWidth={620}>
              <thead>
                <tr>
                  <Th width="26%">When</Th>
                  <Th width="38%">For</Th>
                  <Th width="20%">Result</Th>
                  <Th width="16%">Took</Th>
                </tr>
              </thead>
              <tbody>
                {g.runs.map((r) => (
                  <RunRow key={r.id} r={r} open={open === r.id} onToggle={() => toggle(r.id)} />
                ))}
              </tbody>
            </DataTable>
          )}
        </Section>
      ))}
    </div>
  )
}

function RunRow({ r, open, onToggle }: { r: HookRun; open: boolean; onToggle: () => void }) {
  const res = resultOf(r)
  const ago = since(r.started)
  const onRow = (e: MouseEvent) => {
    if ((e.target as HTMLElement).closest("a, button") || window.getSelection()?.toString()) return
    onToggle()
  }
  return (
    <Fragment>
      <tr id={`run-${r.id}`} data-nav-row="" onClick={onRow} className={cn("cursor-pointer", open && "[&>*]:bg-indigo-500/6")}>
        <RowHead>
          <button
            type="button"
            data-nav-link=""
            aria-expanded={open}
            aria-controls={`out-${r.id}`}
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
              {r.service && <span className="truncate text-muted-foreground">· {r.service}</span>}
            </span>
          ) : (
            <span className="text-muted-foreground">this preview</span>
          )}
        </Td>
        <Td>
          <Pill tone={res.tone} title={r.error || undefined}>
            {res.word}
          </Pill>
        </Td>
        <Td mono muted>
          {durationText(r.duration_ms)}
        </Td>
      </tr>
      {open && (
        <tr id={`out-${r.id}`}>
          <td colSpan={4} style={{ height: "auto", padding: 0 }}>
            <div className="sticky left-0 max-w-[calc(100vw-2.5rem)] bg-logs px-5 py-3 sm:max-w-none">
              {r.error && <p className="m-0 mb-2 text-xs text-red-700 dark:text-red-300">{r.error}</p>}
              {r.output ? (
                <pre
                  aria-label={`Output of ${r.hook}`}
                  className="m-0 max-h-[320px] overflow-auto font-mono text-xs leading-[1.7] whitespace-pre-wrap text-foreground/85"
                >
                  {r.output}
                </pre>
              ) : (
                <p className="m-0 text-xs text-muted-foreground">It wrote nothing.</p>
              )}
            </div>
          </td>
        </tr>
      )}
    </Fragment>
  )
}

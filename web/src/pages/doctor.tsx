import { Check, RotateCw } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"
import { DataTable, RowHead, RowLink, Td, Th, Tr } from "@/components/app/data-table"
import { CleanUpGone } from "@/components/app/doctor-fixes"
import { FindingFix, RestartBroken, type Act } from "@/components/app/finding-fix"
import { CopyCommand, IconButton, PageHeader, Panel, Pill, Section } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { Skeleton } from "@/components/ui/skeleton"
import { apiGet, pagePath } from "@/lib/api"
import { byCause, byPreview, type Check as MachineCheck, type DoctorReport, type Finding, type Touch } from "@/lib/doctor"
import type { Snapshot } from "@/lib/api-types"
import type { Tone } from "@/lib/pill"
import { since } from "@/lib/preview-page"
import { queryClient, useApi } from "@/lib/query"
import { anyBroken, problems, type Problem } from "@/lib/problems"
import { useRouter } from "@/lib/router-context"
import { usePreviewAction } from "@/lib/use-preview-action"
import { cn } from "@/lib/utils"

type View = "cause" | "preview"

/** "just now", "5 min ago". */
const ago = (iso: string) => {
  const s = since(iso)
  return s === "just now" ? s : `${s} ago`
}

const tone: Record<string, Tone> = { ok: "ok", warn: "warn", fail: "bad" }
const word: Record<string, string> = { ok: "Fine", warn: "Look", fail: "Broken" }

/** What needs a look across previews, by cause or by preview. */
export default function DoctorPage() {
  const { search, setParams } = useRouter()
  const r = useApi<DoctorReport>("/api/doctor")
  const view: View = search.get("view") === "preview" ? "preview" : "cause"
  const snap = useApi<Snapshot>("/api/previews")
  const all = problems(snap.data, r.data)
  const n = all.length
  // Broken previews Doctor's own checks don't name (a crashed or unhealthy
  // service): listed here too, so the pill counts what the page lists.
  const broken = all.filter((p) => p.row)
  const findings = byCause(r.data?.findings)
  const act = usePreviewAction()
  const [checking, setChecking] = useState(false)
  const checkAgain = async () => {
    setChecking(true)
    try {
      queryClient.setQueryData(["/api/doctor"], await apiGet<DoctorReport>("/api/doctor?fresh=1"))
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setChecking(false)
    }
  }

  return (
    <>
      <PageHeader
        title="Doctor"
        pill={
          r.data && snap.data ? n === 0 ? <Pill tone="ok">All fine</Pill> : <Pill tone={anyBroken(all) ? "bad" : "warn"}>{`${n} to look at`}</Pill> : undefined
        }
        meta={r.data ? `checked ${ago(r.data.checked)}` : undefined}
        actions={
          <IconButton label="Check again" disabledWhy={checking ? "Checking…" : undefined} onClick={() => void checkAgain()}>
            <RotateCw className={cn(checking && "animate-spin")} />
          </IconButton>
        }
      />
      {r.isPending ? (
        <Skeleton className="h-72 rounded-[14px]" />
      ) : r.isError ? (
        <Panel role="alert" className="px-5 py-4 text-sm text-red-800 dark:text-red-200">
          Doctor couldn't run: {r.error.message}
        </Panel>
      ) : (
        <>
          <Machine checks={r.data.machine ?? []} />
          {broken.length > 0 && <Broken items={broken} act={act} />}
          {findings.length === 0 ? (
            broken.length > 0 ? null : (
              <Panel className="flex items-center gap-3 px-5 py-6 text-sm">
                <Check aria-hidden="true" className="size-4 text-green-600 dark:text-green-400" />
                No preview needs a look.
              </Panel>
            )
          ) : (
            <>
              <div role="radiogroup" aria-label="Group by" className="well -mb-3 flex self-start">
                {(
                  [
                    ["cause", "By cause"],
                    ["preview", "By preview"],
                  ] as const
                ).map(([v, label]) => (
                  <button
                    key={v}
                    type="button"
                    role="radio"
                    aria-checked={view === v}
                    className="seg"
                    onClick={() => setParams({ view: v === "cause" ? null : v }, { replace: true })}
                  >
                    {label}
                  </button>
                ))}
              </div>
              {view === "cause" ? findings.map((f) => <Cause key={f.cause} f={f} act={act} />) : <ByPreview findings={findings} />}
            </>
          )}
        </>
      )}
    </>
  )
}

/** Previews that are broken with no finding of Doctor's: each with its
 * reason, its logs and Restart (the Overview's button). */
function Broken({ items, act }: { items: Problem[]; act: Act }) {
  return (
    <section aria-label="Broken" className="flex flex-col gap-3.5">
      <div className="flex items-center gap-3 px-1">
        <h2 className="m-0 flex items-center gap-2.5 text-[15px] font-medium">
          <Pill tone="bad">Broken</Pill>A service crashed or is unhealthy
        </h2>
        <span className="text-[13px] text-muted-foreground">· {items.length}</span>
      </div>
      <Panel className="flex flex-col">
        <div className="border-b border-border/70 px-5 py-3.5 text-sm">See its logs, fix the cause, and restart it</div>
        <ul className="m-0 flex list-none flex-col p-0">
          {items.map((p) => (
            <li
              key={p.key}
              data-nav-row=""
              className="flex min-h-14 flex-wrap items-center gap-x-4 gap-y-1 border-t border-border/50 px-5 py-2.5 first:border-t-0"
            >
              <span className="min-w-[180px] grow sm:grow-0">
                <RowLink to={pagePath(p.name)}>{p.name}</RowLink>
              </span>
              <span className="order-last min-w-0 basis-full text-[13px] text-muted-foreground sm:order-none sm:flex-1 sm:basis-0 sm:truncate" title={p.what}>
                {p.what}
              </span>
              <Link to={pagePath(p.name, "logs")} className="link text-[13px]">
                Logs
              </Link>
              <RestartBroken id={p.name} act={act} />
            </li>
          ))}
        </ul>
      </Panel>
    </section>
  )
}

/** The machine's checks on one line each, in a compact strip. */
function Machine({ checks }: { checks: MachineCheck[] }) {
  return (
    <Section title="This Mac">
      <Panel className="grid grid-cols-1 divide-y divide-border/70 sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4">
        {checks.map((c, i) => (
          <div key={c.name} className={cn("flex min-w-0 flex-col gap-1.5 px-5 py-3.5", i > 0 && "lg:border-l lg:border-border/70")}>
            <div className="flex items-center gap-2">
              <span className="text-sm font-medium">{c.name}</span>
              {c.status !== "ok" && <Pill tone={tone[c.status]}>{word[c.status]}</Pill>}
            </div>
            <span className={cn("truncate text-xs", c.status === "ok" ? "text-muted-foreground" : "text-amber-800 dark:text-amber-300")} title={c.detail}>
              {c.detail}
            </span>
          </div>
        ))}
      </Panel>
    </Section>
  )
}

/** The finding's fix: what to do, its command, Open Data, and gc's Remove
 * all. Start, Remove, Approve and Delete are on each preview's row. */
function Fix({ f }: { f: Finding }) {
  const perRow = f.previews?.some((t) => t.command)
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
      <span className="text-sm">{f.fix}</span>
      <span className="grow" />
      {f.command && !perRow && <CopyCommand command={f.command} />}
      {f.action === "gc" && <CleanUpGone />}
      {f.action === "data" && (
        <Link to="/data" className="btn no-underline">
          Open Data
        </Link>
      )}
    </div>
  )
}

function PreviewName({ t }: { t: Touch }) {
  if (t.gone) return <span className="text-[15px] font-medium text-muted-foreground line-through decoration-1">{t.id}</span>
  return <RowLink to={pagePath(t.id)}>{t.id}</RowLink>
}

/** By cause (the default): a card per cause: its fix, then the previews
 * it touches. */
function Cause({ f, act }: { f: Finding; act: Act }) {
  const previews = f.previews ?? []
  return (
    <section aria-label={f.title} className="flex flex-col gap-3.5">
      <div className="flex items-center gap-3 px-1">
        <h2 className="m-0 flex items-center gap-2.5 text-[15px] font-medium">
          <Pill tone={tone[f.status]}>{word[f.status]}</Pill>
          {f.title}
        </h2>
        <span className="text-[13px] text-muted-foreground">· {previews.length}</span>
        <details className="ml-auto text-[13px] text-muted-foreground [&[open]>summary]:text-foreground">
          <summary className="cursor-pointer list-none hover:text-foreground">Why</summary>
          <p className="absolute right-6 z-10 mt-2 max-w-[360px] rounded-xl border bg-popover px-4 py-3 text-popover-foreground shadow-lg">{f.why}</p>
        </details>
      </div>
      <Panel className="flex flex-col">
        <div className="border-b border-border/70 px-5 py-3.5">
          <Fix f={f} />
        </div>
        <ul className="m-0 flex list-none flex-col p-0">
          {previews.map((t) => (
            <li
              key={t.id}
              data-nav-row=""
              className="flex min-h-14 flex-wrap items-center gap-x-4 gap-y-1 border-t border-border/50 px-5 py-2.5 first:border-t-0"
            >
              <span className="min-w-[180px] grow sm:grow-0">
                <PreviewName t={t} />
              </span>
              <span className="order-last min-w-0 basis-full text-[13px] text-muted-foreground sm:order-none sm:flex-1 sm:basis-0 sm:truncate" title={t.detail}>
                {t.detail}
              </span>
              {t.command && <CopyCommand command={t.command} />}
              {t.link && (
                <Link to={t.link} className="link text-[13px]">
                  Look
                </Link>
              )}
              <FindingFix f={f} t={t} act={act} />
            </li>
          ))}
        </ul>
      </Panel>
    </section>
  )
}

/** By preview: one table, a row per preview with its findings. */
function ByPreview({ findings }: { findings: Finding[] }) {
  const rows = byPreview(findings)
  return (
    <>
      <DataTable label="Previews with findings" minWidth={720}>
        <thead>
          <tr>
            <Th width="24%">Preview</Th>
            <Th width="14%">State</Th>
            <Th width="62%">Findings</Th>
          </tr>
        </thead>
        <tbody>
          {rows.map((p) => {
            const gone = p.gone
            return (
              <Tr key={p.id} to={gone ? undefined : pagePath(p.id)} className="align-top">
                <RowHead>
                  <PreviewName t={{ id: p.id, detail: "", gone }} />
                </RowHead>
                <Td>
                  <Pill tone={tone[p.status]}>{word[p.status]}</Pill>
                </Td>
                <Td>
                  <ul className="m-0 flex list-none flex-col gap-1 p-0 py-2">
                    {p.items.map(({ finding, touch }) => (
                      <li key={finding.cause} className="min-w-0 truncate text-[13px]">
                        <span className="font-medium">{finding.title}</span>
                        <span className="text-muted-foreground"> · {touch.detail}</span>
                      </li>
                    ))}
                  </ul>
                </Td>
              </Tr>
            )
          })}
        </tbody>
      </DataTable>
    </>
  )
}

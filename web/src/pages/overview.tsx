// The Overview (T-14, option B of the round 3 mockups): is anything wrong,
// and what do I do about it. A card per object that needs you, its fix on
// the card; then a line per project and the last few actions.

import { ArrowRight, Check } from "lucide-react"
import { DataTable, RowHead, RowLink, Td, Th, Tr } from "@/components/app/data-table"
import { FindingFix, type Act } from "@/components/app/finding-fix"
import { PageHeader, Panel, Pill, RefPill, Section } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { StateDot } from "@/components/app/state"
import { Skeleton } from "@/components/ui/skeleton"
import { activityPath, ago, describe } from "@/lib/activity"
import { pagePath } from "@/lib/api"
import type { ActivityList, SharedService, Snapshot } from "@/lib/api-types"
import type { DoctorReport } from "@/lib/doctor"
import { memText, projects, recent, totalMemory } from "@/lib/overview"
import { anyBroken, fixable, problems, type Problem } from "@/lib/problems"
import { useApi } from "@/lib/query"
import { recheck } from "@/lib/recheck"
import { classify } from "@/lib/states"
import { useNow } from "@/lib/use-now"
import { usePreviewAction } from "@/lib/use-preview-action"
import { cn } from "@/lib/utils"

export default function OverviewPage() {
  const snap = useApi<Snapshot>("/api/previews")
  const doctor = useApi<DoctorReport>("/api/doctor")
  const shared = useApi<SharedService[]>("/api/shared")
  const activity = useApi<ActivityList>("/api/activity")
  const act = usePreviewAction()
  const now = useNow(true)

  const list = problems(snap.data, doctor.data)
  const loading = snap.isPending || doctor.isPending
  const lines = projects(snap.data?.previews, shared.data)

  return (
    <>
      <PageHeader
        title="Overview"
        pill={
          loading ? undefined : list.length === 0 ? (
            <Pill tone="ok">All fine</Pill>
          ) : (
            <Pill tone={anyBroken(list) ? "bad" : "warn"}>{`${list.length} need${list.length === 1 ? "s" : ""} you`}</Pill>
          )
        }
        meta={doctor.data ? `checked ${ago(doctor.data.checked, now)}` : undefined}
      />
      {loading ? (
        <Skeleton className="h-72 rounded-[14px]" />
      ) : (
        <>
          <Section title="Needs you" count={list.length || undefined} actions={<SeeAll to="/doctor">Doctor</SeeAll>}>
            {doctor.isError && (
              <Panel role="alert" className="px-5 py-4 text-sm text-red-800 dark:text-red-200">
                Doctor couldn't run: {doctor.error.message}
              </Panel>
            )}
            {list.length === 0 ? (
              <Panel className="flex items-center gap-3 px-5 py-6 text-sm">
                <Check aria-hidden="true" className="size-4 text-green-600 dark:text-green-400" />
                Nothing needs you.
              </Panel>
            ) : (
              <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
                {list.map((p) => (
                  <Card key={p.key} p={p} act={act} />
                ))}
              </div>
            )}
          </Section>

          <div className="grid grid-cols-1 gap-9 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] lg:gap-6">
            <Section
              title="Projects"
              count={lines.length}
              actions={<span className="text-[13px] text-muted-foreground">{memText(totalMemory(snap.data?.previews))} in use</span>}
            >
              {lines.length === 0 ? (
                <Panel className="px-5 py-6 text-sm text-muted-foreground">
                  No previews yet. Run <code className="font-mono text-foreground">alm pv up</code> in a checkout with a manifest.
                </Panel>
              ) : (
                <DataTable size="sm" minWidth={560} label="Projects">
                  <thead>
                    <tr>
                      <Th width="22%">Project</Th>
                      <Th width="44%">Previews</Th>
                      <Th width="16%">Provides</Th>
                      <Th width="18%" align="right">
                        Memory
                      </Th>
                    </tr>
                  </thead>
                  <tbody>
                    {lines.map((p) => {
                      const to = `/?q=${encodeURIComponent(p.project)}`
                      return (
                        <Tr key={p.project} to={to}>
                          <RowHead>
                            <RowLink to={to}>{p.project}</RowLink>
                          </RowHead>
                          <Td>
                            <span className="flex flex-wrap items-center gap-x-1.5 gap-y-1 py-1.5">
                              {p.previews.map((r) => {
                                const look = classify(r.state)
                                return (
                                  <Link
                                    key={r.id}
                                    to={pagePath(r.id)}
                                    title={`${r.id} · ${look.word}`}
                                    className="inline-flex h-6 items-center gap-1 rounded-full bg-foreground/5 px-2 text-xs text-foreground no-underline hover:bg-foreground/9"
                                  >
                                    <StateDot kind={look.kind} className="size-[7px]" />
                                    {r.id.slice(p.project.length + 1)}
                                  </Link>
                                )
                              })}
                            </span>
                          </Td>
                          <Td>{p.provides ? <RefPill to="/shared">{`${p.provides} shared`}</RefPill> : <span className="text-muted-foreground">—</span>}</Td>
                          <Td muted align="right">
                            {p.memory ? memText(p.memory) : "—"}
                          </Td>
                        </Tr>
                      )
                    })}
                  </tbody>
                </DataTable>
              )}
            </Section>

            <Section title="Recent" actions={<SeeAll to="/activity">All</SeeAll>}>
              <Panel>
                {recent(activity.data?.entries).length === 0 ? (
                  <p className="m-0 px-4 py-5 text-[13px] text-muted-foreground">Nothing since the service started.</p>
                ) : (
                  <ul className="m-0 flex list-none flex-col p-0">
                    {recent(activity.data?.entries).map((a) => (
                      <li key={a.id} className="flex min-h-12 items-center gap-3 border-t border-border/50 px-4 py-2 text-[13px] first:border-t-0">
                        <span
                          role="img"
                          aria-label={a.outcome === "failed" ? "Failed" : a.outcome === "running" ? "Running" : "Done"}
                          className={cn(
                            "size-2 shrink-0 rounded-full",
                            a.outcome === "failed" ? "bg-red-500" : a.outcome === "running" ? "animate-pulse bg-indigo-400" : "bg-green-500",
                          )}
                        />
                        <Link to={activityPath(a.id)} className="min-w-0 grow truncate text-foreground no-underline hover:underline" title={describe(a)}>
                          {describe(a)}
                        </Link>
                        <span className="shrink-0 text-xs text-muted-foreground">{ago(a.started, now)}</span>
                      </li>
                    ))}
                  </ul>
                )}
              </Panel>
            </Section>
          </div>
        </>
      )}
    </>
  )
}

function SeeAll({ to, children }: { to: string; children: string }) {
  return (
    <Link to={to} className="link inline-flex items-center gap-1 text-[13px]">
      {children}
      <ArrowRight aria-hidden="true" className="size-3.5" />
    </Link>
  )
}

function Name({ p }: { p: Problem }) {
  if (p.gone) return <span className="text-[15px] font-medium text-muted-foreground line-through decoration-1">{p.name}</span>
  return <RowLink to={p.check ? "/doctor" : pagePath(p.name)}>{p.name}</RowLink>
}

/** The card's one button: the finding's fix, Restart for a broken preview
 * Doctor doesn't name, else a link to where to look. */
function Fix({ p, act }: { p: Problem; act: Act }) {
  if (p.finding && p.touch && fixable(p.finding, p.touch)) return <FindingFix f={p.finding} t={p.touch} act={act} wordy />
  if (p.row)
    return (
      <button
        type="button"
        className="btn h-8 px-3 text-[13px]"
        disabled={act.busy !== ""}
        onClick={() => void act.run(p.row!.id, "restart", "Restarting").then(recheck)}
      >
        Restart
      </button>
    )
  return (
    <Link to={p.touch?.link ?? "/doctor"} className="btn h-8 px-3 text-[13px] no-underline">
      Look
    </Link>
  )
}

function Card({ p, act }: { p: Problem; act: Act }) {
  return (
    <Panel
      role="group"
      aria-label={p.name}
      className={cn("flex flex-col gap-2.5 border-l-[3px] px-5 py-4", p.tone === "bad" ? "border-l-red-500/80" : "border-l-amber-500/80")}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <Pill tone={p.tone}>{p.tone === "bad" ? "Broken" : "Look"}</Pill>
        <span className="min-w-0 truncate">
          <Name p={p} />
        </span>
      </div>
      <p className="m-0 line-clamp-2 min-h-[2lh] text-[13px] text-muted-foreground" title={p.what}>
        {p.what}
      </p>
      <div className="mt-auto flex items-center gap-3">
        <Fix p={p} act={act} />
        <span className="grow" />
        {p.more > 0 && (
          <Link to="/doctor" className="link shrink-0 text-[13px]">
            +{p.more} on Doctor
          </Link>
        )}
      </div>
    </Panel>
  )
}

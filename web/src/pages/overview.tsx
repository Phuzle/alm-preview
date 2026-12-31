// T-14 mockup: the Overview page. It answers "is anything wrong, and what
// do I do about it" in one look: what needs you first, each row with its
// fix; then what runs; then what happened lately. Option A is a list and
// three tiles; option B is cards per problem and a table per project.

import { ArrowRight, Check } from "lucide-react"
import { toast } from "sonner"
import { DataTable, RowHead, RowLink, Td, Th, Tr } from "@/components/app/data-table"
import { MockupSwitch } from "@/components/app/mockup-switch"
import { useOption } from "@/lib/use-option"
import { PageHeader, Panel, Pill, RefPill, Section } from "@/components/app/parts"
import { Link } from "@/components/app/router"
import { StateDot } from "@/components/app/state"
import { Skeleton } from "@/components/ui/skeleton"
import { activityPath, ago, describe, isShared } from "@/lib/activity"
import type { Activity, ActivityList, SharedService, Snapshot } from "@/lib/api-types"
import { pagePath } from "@/lib/api"
import type { DoctorReport } from "@/lib/doctor"
import { counts, memText, projects, providers, recent, troubles, type Fix, type Trouble } from "@/lib/overview"
import { useApi } from "@/lib/query"
import { classify, type Kind } from "@/lib/states"
import { usePreviewAction } from "@/lib/use-preview-action"
import { useNow } from "@/lib/use-now"
import { cn } from "@/lib/utils"

type Act = ReturnType<typeof usePreviewAction>

export default function OverviewPage() {
  const option = useOption()
  const snap = useApi<Snapshot>("/api/previews")
  const doctor = useApi<DoctorReport>("/api/doctor")
  const shared = useApi<SharedService[]>("/api/shared")
  const activity = useApi<ActivityList>("/api/activity")
  const act = usePreviewAction()
  const now = useNow(true)

  const list = troubles(snap.data, doctor.data)
  const worst = list.some((t) => t.tone === "bad") ? "bad" : "warn"
  const loading = snap.isPending || doctor.isPending

  return (
    <>
      <PageHeader
        title="Overview"
        pill={
          loading ? undefined : list.length === 0 ? (
            <Pill tone="ok">All fine</Pill>
          ) : (
            <Pill tone={worst}>{`${list.length} need${list.length === 1 ? "s" : ""} you`}</Pill>
          )
        }
        meta={doctor.data ? `checked ${ago(doctor.data.checked, now)}` : undefined}
        actions={<MockupSwitch a="list" b="cards" />}
      />
      {loading ? (
        <Skeleton className="h-72 rounded-[14px]" />
      ) : option === "a" ? (
        <OptionA list={list} act={act} snap={snap.data} shared={shared.data} activity={activity.data} now={now} />
      ) : (
        <OptionB list={list} act={act} snap={snap.data} shared={shared.data} activity={activity.data} now={now} />
      )}
    </>
  )
}

interface Props {
  list: Trouble[]
  act: Act
  snap?: Snapshot
  shared?: SharedService[]
  activity?: ActivityList
  now: number
}

// ---- shared bits ----

function FixButton({ fix, act, className }: { fix?: Fix; act: Act; className?: string }) {
  if (!fix) return null
  const cls = cn("btn h-8 shrink-0 px-3 text-[13px] no-underline", className)
  if (fix.kind === "link")
    return (
      <Link to={fix.to} className={cls}>
        {fix.label}
      </Link>
    )
  if (fix.kind === "pretend")
    return (
      <button type="button" className={cls} title={`Mockup: ${fix.does}`} onClick={() => toast(`Mockup: this ${fix.does}`)}>
        {fix.label}
      </button>
    )
  return (
    <button
      type="button"
      className={cls}
      disabled={act.busy !== ""}
      onClick={() => void act.run(fix.id, fix.kind, fix.kind === "start" ? "Starting" : "Restarting")}
    >
      {fix.label}
    </button>
  )
}

function Name({ t }: { t: Trouble }) {
  if (!t.to) return <span className="text-[15px] font-medium text-muted-foreground line-through decoration-1">{t.name}</span>
  return <RowLink to={t.to}>{t.name}</RowLink>
}

function More({ n }: { n: number }) {
  if (!n) return null
  return (
    <Link to="/doctor" className="link shrink-0 text-[13px]">
      +{n} on Doctor
    </Link>
  )
}

function AllFine() {
  return (
    <Panel className="flex items-center gap-3 px-5 py-6 text-sm">
      <Check aria-hidden="true" className="size-4 text-green-600 dark:text-green-400" />
      Nothing needs you.
    </Panel>
  )
}

const kindWords: [Kind, string, string][] = [
  ["failing", "broken", "broken"],
  ["starting", "starting", "running"],
  ["running", "running", "running"],
  ["asleep", "asleep", "asleep"],
  ["stopped", "stopped", "all"],
]

function SeeAll({ to, children }: { to: string; children: string }) {
  return (
    <Link to={to} className="link inline-flex items-center gap-1 text-[13px]">
      {children}
      <ArrowRight aria-hidden="true" className="size-3.5" />
    </Link>
  )
}

/** "Started shop/main" with the preview as a link. */
function What({ a }: { a: Activity }) {
  const text = describe(a)
  const at = text.lastIndexOf(a.target)
  if (isShared(a.kind) || at < 0) return <span className="truncate">{text}</span>
  return (
    <span className="truncate">
      {text.slice(0, at)}
      <Link to={pagePath(a.target)} className="link">
        {a.target}
      </Link>
      {text.slice(at + a.target.length)}
    </span>
  )
}

// ---- option A: one list, three tiles, recent actions ----

function OptionA({ list, act, snap, shared, activity, now }: Props) {
  const c = counts(snap?.previews)
  const provs = providers(shared)
  const sharedCount = (shared ?? []).length
  return (
    <>
      <Section title="Needs you" count={list.length || undefined} actions={<SeeAll to="/doctor">Doctor</SeeAll>}>
        {list.length === 0 ? (
          <AllFine />
        ) : (
          <Panel>
            <ul className="m-0 flex list-none flex-col p-0">
              {list.map((t) => (
                <li
                  key={t.key}
                  data-nav-row=""
                  className="flex min-h-16 flex-wrap items-center gap-x-4 gap-y-1 border-t border-border/50 px-5 py-3 first:border-t-0"
                >
                  <Pill tone={t.tone} className="w-[72px] justify-center">
                    {t.word}
                  </Pill>
                  <span className="w-[190px] min-w-0 truncate">
                    <Name t={t} />
                  </span>
                  <span className="min-w-0 flex-1 basis-[240px] truncate text-[13px] text-muted-foreground" title={t.what}>
                    {t.what}
                  </span>
                  <More n={t.more} />
                  <FixButton fix={t.fix} act={act} />
                </li>
              ))}
            </ul>
          </Panel>
        )}
      </Section>

      <Section title="Running">
        <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
          <Panel className="flex flex-col gap-3 px-5 py-4">
            <div className="flex items-baseline justify-between">
              <Link to="/" className="text-sm font-medium text-foreground no-underline hover:underline">
                Previews
              </Link>
              <span className="text-[26px] leading-none font-medium tabular-nums">{c.total}</span>
            </div>
            <ul className="m-0 flex list-none flex-wrap gap-2 p-0">
              {kindWords
                .filter(([k]) => c.byKind[k])
                .map(([k, word, f]) => (
                  <li key={k}>
                    <Link
                      to={f === "all" ? "/" : `/?f=${f}`}
                      className="inline-flex h-7 items-center gap-1.5 rounded-full bg-foreground/5 px-2.5 text-[13px] text-foreground no-underline hover:bg-foreground/9"
                    >
                      <StateDot kind={k} className="size-2" />
                      {c.byKind[k]} {word}
                    </Link>
                  </li>
                ))}
            </ul>
          </Panel>
          <Panel className="flex flex-col gap-3 px-5 py-4">
            <div className="flex items-baseline justify-between">
              <Link to="/shared" className="text-sm font-medium text-foreground no-underline hover:underline">
                Shared services
              </Link>
              <span className="text-[26px] leading-none font-medium tabular-nums">{sharedCount}</span>
            </div>
            <ul className="m-0 flex list-none flex-col gap-1.5 p-0 text-[13px]">
              {provs.map((p) => (
                <li key={p.provider} className="flex min-w-0 items-center gap-2">
                  <Link to={pagePath(p.provider)} className="link shrink-0">
                    {p.provider}
                  </Link>
                  <span className="truncate text-muted-foreground" title={p.services.join(", ")}>
                    {p.services.join(", ")} · {p.users.length ? `${p.users.length} user${p.users.length === 1 ? "" : "s"}` : "unused"}
                  </span>
                </li>
              ))}
            </ul>
          </Panel>
          <Panel className="flex flex-col gap-3 px-5 py-4">
            <div className="flex items-baseline justify-between">
              <span className="text-sm font-medium">Memory</span>
              <span className="text-[26px] leading-none font-medium tabular-nums">{memText(c.memory)}</span>
            </div>
            <ul className="m-0 flex list-none flex-col gap-2 p-0 text-[13px]">
              {c.top.slice(0, 3).map((m) => (
                <li key={m.id} className="flex flex-col gap-1">
                  <div className="flex justify-between gap-2">
                    <Link to={pagePath(m.id)} className="link truncate">
                      {m.id}
                    </Link>
                    <span className="shrink-0 text-muted-foreground tabular-nums">{memText(m.bytes)}</span>
                  </div>
                  <div className="h-1 rounded-full bg-foreground/7">
                    <div className="h-1 rounded-full bg-indigo-500/70" style={{ width: `${Math.max(4, (m.bytes / c.memory) * 100)}%` }} />
                  </div>
                </li>
              ))}
            </ul>
          </Panel>
        </div>
      </Section>

      <Section title="Recent" actions={<SeeAll to="/activity">Activity</SeeAll>}>
        <DataTable size="sm" minWidth={640} label="Recent actions">
          <thead>
            <tr>
              <Th width="12%">Result</Th>
              <Th width="58%">What</Th>
              <Th width="16%">From</Th>
              <Th width="14%" align="right">
                When
              </Th>
            </tr>
          </thead>
          <tbody>
            {recent(activity?.entries).map((a) => (
              <Tr key={a.id} to={activityPath(a.id)}>
                <Td>
                  <Pill tone={a.outcome === "failed" ? "bad" : a.outcome === "running" ? "idle" : "ok"}>
                    {a.outcome === "failed" ? "Failed" : a.outcome === "running" ? "Running" : "Done"}
                  </Pill>
                </Td>
                <RowHead className="text-sm">
                  <What a={a} />
                </RowHead>
                <Td muted>{{ app: "Dashboard", extension: "Extension", cli: "Terminal", service: "Service" }[a.who] ?? a.who}</Td>
                <Td muted align="right">
                  {ago(a.started, now)}
                </Td>
              </Tr>
            ))}
          </tbody>
        </DataTable>
      </Section>
    </>
  )
}

// ---- option B: a card per problem, a table per project, recent beside it ----

function OptionB({ list, act, snap, shared, activity, now }: Props) {
  const lines = projects(snap?.previews)
  const provs = providers(shared)
  const c = counts(snap?.previews)
  return (
    <>
      <Section title="Needs you" count={list.length || undefined} actions={<SeeAll to="/doctor">Doctor</SeeAll>}>
        {list.length === 0 ? (
          <AllFine />
        ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
            {list.map((t) => (
              <Panel
                key={t.key}
                className={cn("flex flex-col gap-2.5 border-l-[3px] px-5 py-4", t.tone === "bad" ? "border-l-red-500/80" : "border-l-amber-500/80")}
              >
                <div className="flex min-w-0 items-center gap-2.5">
                  <Pill tone={t.tone}>{t.word}</Pill>
                  <span className="min-w-0 truncate">
                    <Name t={t} />
                  </span>
                </div>
                <p className="m-0 line-clamp-2 min-h-[2lh] text-[13px] text-muted-foreground" title={t.what}>
                  {t.what}
                </p>
                <div className="mt-auto flex items-center gap-3">
                  <FixButton fix={t.fix} act={act} />
                  <span className="grow" />
                  <More n={t.more} />
                </div>
              </Panel>
            ))}
          </div>
        )}
      </Section>

      <div className="grid grid-cols-1 gap-9 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] lg:gap-6">
        <Section title="Projects" count={lines.length} actions={<span className="text-[13px] text-muted-foreground">{memText(c.memory)} in use</span>}>
          <DataTable size="sm" minWidth={560} label="Projects">
            <thead>
              <tr>
                <Th width="24%">Project</Th>
                <Th width="40%">Previews</Th>
                <Th width="18%">Provides</Th>
                <Th width="18%" align="right">
                  Memory
                </Th>
              </tr>
            </thead>
            <tbody>
              {lines.map((p) => {
                const provides = provs.filter((s) => s.provider.startsWith(`${p.project}/`))
                return (
                  <Tr key={p.project} to={`/?q=${encodeURIComponent(p.project)}`}>
                    <RowHead>
                      <RowLink to={`/?q=${encodeURIComponent(p.project)}`}>{p.project}</RowLink>
                    </RowHead>
                    <Td>
                      <span className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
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
                    <Td>
                      {provides.length ? (
                        <RefPill to="/shared">{`${provides.reduce((n, s) => n + s.services.length, 0)} shared`}</RefPill>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </Td>
                    <Td muted align="right">
                      {p.memory ? memText(p.memory) : "—"}
                    </Td>
                  </Tr>
                )
              })}
            </tbody>
          </DataTable>
        </Section>

        <Section title="Recent" actions={<SeeAll to="/activity">All</SeeAll>}>
          <Panel>
            <ul className="m-0 flex list-none flex-col p-0">
              {recent(activity?.entries, 7).map((a) => (
                <li key={a.id} className="flex min-h-12 items-center gap-3 border-t border-border/50 px-4 py-2 text-[13px] first:border-t-0">
                  <span
                    aria-label={a.outcome}
                    className={cn(
                      "size-2 shrink-0 rounded-full",
                      a.outcome === "failed" ? "bg-red-500" : a.outcome === "running" ? "bg-indigo-400" : "bg-green-500",
                    )}
                  />
                  <Link to={activityPath(a.id)} className="min-w-0 grow truncate text-foreground no-underline hover:underline">
                    {describe(a)}
                  </Link>
                  <span className="shrink-0 text-xs text-muted-foreground">{ago(a.started, now)}</span>
                </li>
              ))}
            </ul>
          </Panel>
        </Section>
      </div>
    </>
  )
}

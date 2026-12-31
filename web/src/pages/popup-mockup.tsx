// T-15 mockup: the extension popup in the dashboard's look, at its real
// size (360 px wide), on the dashboard's dev server so it needs no
// extension. Pick which tab it's opened on; A/B in the address (?option=b).
// A: this tab, then a short list of previews. B: this tab only, with three
// counts that open the dashboard. Both show Doctor's count.

import { ChevronDown, ExternalLink, Moon, MoreHorizontal, Stethoscope, Sun } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { MockupSwitch } from "@/components/app/mockup-switch"
import { useOption } from "@/lib/use-option"
import { Pill, StatePill } from "@/components/app/parts"
import { Logo, StateDot } from "@/components/app/state"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import type { HostInfo, Row, Snapshot } from "@/lib/api-types"
import { troubleCount, type DoctorReport } from "@/lib/doctor"
import { useApi } from "@/lib/query"
import { useRouter } from "@/lib/router-context"
import { classify, type Kind } from "@/lib/states"
import { useTheme } from "@/lib/theme-context"
import { usePreviewAction } from "@/lib/use-preview-action"
import { cn } from "@/lib/utils"
import { backendsFor, control, rowAction, rowOf, shortList, slugOf, type Backend } from "@/popup/logic"

type Act = ReturnType<typeof usePreviewAction>

const tabs = [
  { url: "https://checkout.shop.localhost/cart", label: "checkout.shop.localhost (running, 5 to switch)" },
  { url: "https://new-nav.docs-site.localhost/", label: "new-nav.docs-site.localhost (3 to switch)" },
  { url: "https://payments.shop.localhost/", label: "payments.shop.localhost (asleep)" },
  { url: "https://legacy-cart.shop.localhost/", label: "legacy-cart.shop.localhost (broken)" },
  { url: "https://github.com/", label: "github.com (not a preview)" },
]

const open = (path: string) => window.open(path, "_blank", "noopener")

export default function PopupMockup() {
  const option = useOption()
  const { search } = useRouter()
  const [url, setUrl] = useState(tabs[Number(search.get("tab") ?? 0)]?.url ?? tabs[0].url)
  const { resolved, setTheme } = useTheme()
  // ?bare=1: the popup alone at the page's corner, for screenshots; the
  // title gives its height once drawn.
  const frame = useRef<HTMLDivElement>(null)
  const bare = search.get("bare") === "1"
  useEffect(() => {
    if (!bare) return
    const t = window.setInterval(() => {
      const h = frame.current?.firstElementChild?.getBoundingClientRect().height
      if (h && h > 320) document.title = `h=${Math.ceil(h)}`
    }, 200)
    return () => window.clearInterval(t)
  }, [bare])
  if (bare)
    return (
      <div ref={frame} data-bare="" className="w-[360px]">
        <Popup url={url} option={option} />
      </div>
    )
  return (
    <div className="relative min-h-svh overflow-x-clip">
      <div aria-hidden="true" className="halo pointer-events-none absolute inset-x-0 top-0 h-[720px]" />
      <div className="relative mx-auto flex max-w-[1180px] flex-col gap-8 px-6 pt-8 pb-16">
        <div className="flex flex-wrap items-center gap-4">
          <h1 className="m-0 text-[26px] font-medium tracking-[-0.02em]">Extension popup</h1>
          <span className="text-sm text-muted-foreground">mockup at its real size · T-15</span>
          <span className="grow" />
          <MockupSwitch a="tab + list" b="tab only" />
          <button type="button" className="btn" onClick={() => setTheme(resolved === "dark" ? "light" : "dark")}>
            {resolved === "dark" ? <Sun className="size-4" /> : <Moon className="size-4" />}
            {resolved === "dark" ? "Light" : "Dark"}
          </button>
        </div>
        <label className="flex flex-wrap items-center gap-3 text-sm">
          <span className="text-muted-foreground">Opened on</span>
          <select value={url} onChange={(e) => setUrl(e.target.value)} className="btn h-9 pr-8 font-mono text-[13px]">
            {tabs.map((t) => (
              <option key={t.url} value={t.url}>
                {t.label}
              </option>
            ))}
          </select>
        </label>
        <div data-popup-frame="" className="w-[360px] overflow-hidden rounded-[14px] border border-border shadow-2xl shadow-black/20">
          <Popup url={url} option={option} />
        </div>
      </div>
    </div>
  )
}

function Popup({ url, option }: { url: string; option: "a" | "b" }) {
  const snap = useApi<Snapshot>("/api/previews")
  const doctor = useApi<DoctorReport>("/api/doctor")
  const act = usePreviewAction()
  const host = new URL(url).hostname
  const info = (snap.data?.hosts ?? []).find((h) => h.host === host)
  const n = troubleCount(doctor.data)
  const bad = (doctor.data?.findings ?? []).some((f) => f.status === "fail")
  if (!snap.data) return <div className="h-[420px] bg-background" />
  return (
    <div className="relative flex max-h-[600px] min-h-[300px] flex-col bg-background text-[14px]">
      <div aria-hidden="true" className="halo pointer-events-none absolute inset-x-0 top-0 h-[260px] opacity-80" />
      <header className="relative flex h-12 shrink-0 items-center gap-2 pr-2 pl-3.5">
        <Logo className="size-5" />
        <strong className="grow text-sm font-semibold">alm-preview</strong>
        {option === "a" && n > 0 && <DoctorChip n={n} bad={bad} />}
        <button type="button" aria-label="More" className="flex size-8 items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7">
          <MoreHorizontal className="size-4" />
        </button>
      </header>
      <div className="relative flex min-h-0 grow flex-col gap-3 overflow-y-auto px-3 pb-3">
        {info ? <ThisTab snap={snap.data} info={info} act={act} /> : <NotAPreview host={host} />}
        {option === "a" ? <Others snap={snap.data} info={info} act={act} /> : <Counts snap={snap.data} n={n} bad={bad} />}
      </div>
      <footer className="relative border-t border-border/70 p-3">
        <button
          type="button"
          className="btn btn-primary h-9 w-full justify-center"
          onClick={() => open(info ? `/p/${(rowOf(snap.data, info.id)?.id ?? info.id).split("/").map(encodeURIComponent).join("/")}` : "/")}
        >
          Open dashboard
          <ExternalLink className="size-3.5" />
        </button>
      </footer>
    </div>
  )
}

function DoctorChip({ n, bad }: { n: number; bad: boolean }) {
  return (
    <button
      type="button"
      onClick={() => open("/doctor")}
      title="Open Doctor"
      className={cn(
        "inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium hover:brightness-110",
        bad ? "bg-red-100 text-red-800 dark:bg-red-400/13 dark:text-red-300" : "bg-amber-100 text-amber-800 dark:bg-amber-400/12 dark:text-amber-300",
      )}
    >
      <Stethoscope className="size-3.5" />
      {n} to fix
    </button>
  )
}

/** The one action that fixes this preview's state, said as a verb. */
function MainAction({ row, act }: { row: Row; act: Act }) {
  const k = classify(row.state).kind
  const a =
    k === "asleep" ? (["wake", "Wake"] as const) : k === "stopped" ? (["start", "Start"] as const) : k === "failing" ? (["restart", "Restart"] as const) : null
  if (!a) return null
  return (
    <button
      type="button"
      className={cn("btn h-8 px-3 text-[13px]", k !== "failing" && "btn-primary")}
      disabled={act.busy !== ""}
      onClick={() => void act.run(row.id, a[0], a[1] === "Wake" ? "Waking" : a[1] === "Start" ? "Starting" : "Restarting")}
    >
      {a[1]}
    </button>
  )
}

function ThisTab({ snap, info, act }: { snap: Snapshot; info: HostInfo; act: Act }) {
  const all = backendsFor(snap, info, undefined)
  const [picked, setPicked] = useState(info.id)
  const backends = all.map((b) => ({ ...b, on: b.id === picked }))
  const on = backends.find((b) => b.on) ?? backends[0]
  const answering = rowOf(snap, on.id)
  const look = classify(answering?.state)
  const kind = control(backends.length)
  const pick = (b: Backend) => {
    setPicked(b.id)
    toast(b.own ? `This tab uses ${slugOf(info.id)} again` : `This tab now goes to ${b.label}`, { description: "Mockup: the tab reloads with the header" })
  }
  return (
    <section aria-label="This tab" className="glass flex flex-col gap-3 p-3.5">
      <div className="flex min-w-0 items-center gap-2">
        <span className="text-xs text-subtle">This tab</span>
        <span className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={info.host}>
          {info.host}
        </span>
      </div>
      <div className="flex min-w-0 items-center gap-2.5">
        <button
          type="button"
          onClick={() => open(`/p/${on.id}`)}
          className="min-w-0 truncate text-left text-[15px] font-medium text-foreground hover:underline"
          title={`Open ${on.id} in the dashboard`}
        >
          {on.id}
        </button>
        <StatePill state={answering?.state} />
        <span className="grow" />
        {answering && <MainAction row={answering} act={act} />}
      </div>
      {look.kind === "failing" && answering?.trouble && (
        <div className="-mt-1.5 flex items-center gap-2 text-xs">
          <span className="min-w-0 truncate font-mono text-red-700 dark:text-red-300" title={answering.trouble}>
            {answering.trouble}
          </span>
          <button type="button" className="link shrink-0" onClick={() => open(`/p/${on.id}/logs`)}>
            Logs
          </button>
        </div>
      )}
      {kind !== "none" && (
        <div className="flex flex-col gap-1.5">
          <span className="text-xs text-subtle">Backend for this tab</span>
          {kind === "segmented" ? (
            <div
              role="radiogroup"
              aria-label="Backend for this tab"
              className="well grid"
              style={{ gridTemplateColumns: `repeat(${backends.length}, minmax(0, 1fr))` }}
            >
              {backends.map((b) => (
                <button
                  key={b.id}
                  type="button"
                  role="radio"
                  aria-checked={b.on}
                  className="seg justify-center gap-1.5 truncate px-2"
                  onClick={() => !b.on && pick(b)}
                >
                  <StateDot kind={b.look.kind} className="size-[7px]" />
                  <span className="truncate">{b.own ? slugOf(b.id) : b.label}</span>
                </button>
              ))}
            </div>
          ) : (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button type="button" className="btn h-9 w-full justify-start">
                  <StateDot kind={on.look.kind} className="size-[7px]" />
                  <span className="truncate">{on.own ? `${slugOf(on.id)} (its own)` : on.label}</span>
                  <span className="ml-auto text-xs text-muted-foreground">{backends.length - 1} others</span>
                  <ChevronDown className="size-4 text-muted-foreground" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" className="w-[306px]">
                {backends.map((b) => (
                  <DropdownMenuItem key={b.id} onSelect={() => pick(b)}>
                    <StateDot kind={b.look.kind} className="size-[7px]" />
                    <span className={cn("truncate", b.on && "font-medium")}>{b.own ? `${slugOf(b.id)} (its own)` : b.label}</span>
                    {b.look.kind !== "running" && <span className="ml-auto text-xs text-muted-foreground">{b.look.word}</span>}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          <span className="text-xs text-muted-foreground">
            {on.own
              ? "Only this tab. Other tabs keep theirs."
              : on.look.kind === "asleep"
                ? `Waking ${on.label} for this tab only.`
                : `Only this tab goes to ${on.label}.`}
          </span>
        </div>
      )}
    </section>
  )
}

function NotAPreview({ host }: { host: string }) {
  return (
    <section className="glass flex flex-col gap-1 p-3.5 text-[13px]">
      <span className="font-mono text-xs text-muted-foreground">{host}</span>
      <span className="text-muted-foreground">Not a preview.</span>
    </section>
  )
}

const verb = { sleep: "Sleep", wake: "Wake", start: "Start", restart: "Restart" } as const

/** A: up to four other previews, this tab's project first, trouble first. */
function Others({ snap, info, act }: { snap: Snapshot; info?: HostInfo; act: Act }) {
  const { rows, total } = shortList(snap, info?.project, info?.id, 5)
  const shown = rows.filter((r) => r.row.id !== info?.id).slice(0, 4)
  return (
    <section aria-label="Previews" className="flex flex-col">
      <div className="flex items-center px-1 pb-1.5">
        <span className="grow text-xs text-subtle">Previews</span>
        <button type="button" className="link text-xs" onClick={() => open("/")}>
          All {total}
        </button>
      </div>
      <div className="glass flex flex-col py-1">
        {shown.map((r) => {
          // Broken: Restart fixes it; Sleep (today's popup) only hides it.
          const a = r.look.kind === "failing" ? "restart" : rowAction(r.look.kind)
          return (
            <div key={r.row.id} className="flex min-h-11 items-center gap-2.5 px-3">
              <StateDot kind={r.look.kind} className="size-2" />
              <button
                type="button"
                onClick={() => open(`/p/${r.row.id}`)}
                className="min-w-0 grow truncate text-left text-[13px] hover:underline"
                title={r.row.id}
              >
                {r.row.id}
              </button>
              {r.look.kind === "failing" && <Pill tone="bad">Broken</Pill>}
              {a && (
                <button
                  type="button"
                  className="btn h-7 px-2.5 text-xs"
                  disabled={act.busy !== ""}
                  onClick={() => void act.run(r.row.id, a, { wake: "Waking", start: "Starting", restart: "Restarting", sleep: "Putting to sleep" }[a])}
                >
                  {verb[a]}
                </button>
              )}
            </div>
          )
        })}
      </div>
    </section>
  )
}

/** B: three counts, each opening the dashboard where the detail is. */
function Counts({ snap, n, bad }: { snap: Snapshot; n: number; bad: boolean }) {
  const c: Record<Kind, number> = { failing: 0, starting: 0, running: 0, asleep: 0, stopped: 0, down: 0, unknown: 0 }
  for (const r of snap.previews ?? []) c[classify(r.state).kind]++
  const tiles: { label: string; value: number; to: string; tone?: string }[] = [
    { label: "running", value: c.running + c.starting, to: "/?f=running" },
    { label: "asleep", value: c.asleep, to: "/?f=asleep" },
    {
      label: "to fix",
      value: n,
      to: "/doctor",
      tone: n === 0 ? undefined : bad ? "text-red-700 dark:text-red-300" : "text-amber-700 dark:text-amber-300",
    },
  ]
  return (
    <div className="grid grid-cols-3 gap-2">
      {tiles.map((t) => (
        <button
          key={t.label}
          type="button"
          onClick={() => open(t.to)}
          className="glass flex flex-col items-start gap-0.5 px-3 py-2.5 text-left hover:brightness-105"
        >
          <span className={cn("text-[20px] leading-tight font-medium tabular-nums", t.tone)}>{t.value}</span>
          <span className="flex items-center gap-1 text-xs text-muted-foreground">
            {t.label === "to fix" && <Stethoscope className="size-3" />}
            {t.label}
          </span>
        </button>
      ))}
    </div>
  )
}

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { ExternalLink, MoreHorizontal, Stethoscope } from "lucide-react"
import { ApiError, apiOptions, apiSend, previewPath } from "@/lib/api"
import type { DoctorReport, Settings, Snapshot } from "@/lib/api-types"
import { anyBroken, problems } from "@/lib/problems"
import { queryClient, signedOut, useApi } from "@/lib/query"
import { applyTheme, type Theme } from "@/lib/theme-context"
import { cn } from "@/lib/utils"
import { API, currentTab, forget, openDashboard, send, store, stored, tabHeaders, version, type Stored } from "./ext"
import { useLiveSnapshot, type Conn } from "./live"
import { cardPreview, findHost, headerFor, others, previewPage, rowOf, type Backend, type TabHeader } from "./logic"
import { Logo } from "@/components/app/state"
import { Pair } from "./pair"
import { ShortList } from "./short-list"
import { ThisTab } from "./this-tab"

const isTheme = (t: unknown): t is Theme => t === "light" || t === "dark" || t === "system"

export function Popup() {
  const [boot, setBoot] = useState<Stored | null>(null)
  const [token, setToken] = useState<string | undefined>()
  const [notice, setNotice] = useState("")
  const [tab, setTab] = useState<chrome.tabs.Tab>()
  const [headers, setHeaders] = useState<Record<string, TabHeader>>({})
  const [busy, setBusy] = useState<Set<string>>(new Set())
  const [message, setMessage] = useState("")
  const [wakeTimes, setWakeTimes] = useState<Record<string, number>>({})
  const [menu, setMenu] = useState(false)
  const [banner, setBanner] = useState(false)
  const waking = useRef(new Map<string, number>()) // id → when this popup started waking it

  useEffect(() => {
    ;(async () => {
      const s = await stored()
      apiOptions.base = s.apiBase ?? API
      apiOptions.token = s.token
      setToken(s.token)
      setWakeTimes(s.wakeTimes ?? {})
      setBanner(Boolean(s.banner))
      const t = await currentTab()
      setTab(t)
      if (t?.id !== undefined) setHeaders(await tabHeaders(t.id))
      setBoot(s)
    })()
  }, [])

  const unpaired = useCallback(() => {
    apiOptions.token = undefined
    setToken(undefined)
    forget("token")
    setNotice("This browser isn't paired any more. Run `alm pv pair` for a new code.")
  }, [])
  useEffect(() => {
    signedOut.handler = unpaired
  }, [unpaired])

  const paired = Boolean(boot && token)
  const snapQ = useApi<Snapshot>(paired ? "/api/previews" : null)
  const settings = useApi<Settings>(paired ? "/api/settings" : null)
  const doctor = useApi<DoctorReport>(paired ? "/api/doctor" : null)

  // The theme the dashboard set, kept for the next popup's first paint.
  useEffect(() => {
    const t = settings.data?.theme
    if (!isTheme(t)) return
    localStorage.setItem("theme", t)
    applyTheme(t)
    if (t !== "system") return
    const mq = window.matchMedia("(prefers-color-scheme: dark)")
    const f = () => applyTheme("system")
    mq.addEventListener("change", f)
    return () => mq.removeEventListener("change", f)
  }, [settings.data?.theme])

  useEffect(() => {
    const b = settings.data?.banner
    // Keep the copy the banner script reads in step with the service.
    if (typeof b === "boolean") store({ banner: b })
  }, [settings.data?.banner])

  const recordWake = useCallback(
    (id: string, seconds: number) => {
      const next = { ...wakeTimes, [id]: Math.round(seconds * 10) / 10 }
      setWakeTimes(next)
      store({ wakeTimes: next })
    },
    [wakeTimes],
  )

  const onSnapshot = useCallback(
    (s: Snapshot) => {
      send({ type: "snapshot", snapshot: s }).catch(() => undefined)
      // A preview woken by picking it as this tab's backend: how long it took.
      for (const [id, t0] of waking.current) {
        if (rowOf(s, id)?.state === "running") {
          waking.current.delete(id)
          recordWake(id, (Date.now() - t0) / 1000)
        }
      }
    },
    [recordWake],
  )
  const live = useLiveSnapshot(paired, onSnapshot, unpaired)

  const snap = snapQ.data
  const info = findHost(snap, tab?.url)
  const active = info ? headers[info.host] : undefined
  // The list leaves out the preview the card shows (names once), which is
  // the tab's own when a stale header points at a rule that's gone.
  const card = cardPreview(snap, info, active)
  const list = useMemo(() => others(snap, info?.project, card), [snap, info?.project, card])
  // The one count every page shows: objects that need you (problems.ts).
  const trouble = problems(snap, doctor.data)
  const wakeSeconds = (id: string) => {
    if (wakeTimes[id]) return wakeTimes[id]
    const known = Object.values(wakeTimes).sort((a, b) => a - b)
    return known.length ? known[Math.floor(known.length / 2)] : undefined
  }

  const run = async (id: string, fn: () => Promise<unknown>) => {
    setBusy((b) => new Set(b).add(id))
    setMessage("")
    try {
      await fn()
    } catch (e) {
      setMessage((e as Error).message)
    }
    setBusy((b) => {
      const n = new Set(b)
      n.delete(id)
      return n
    })
    snapQ.refetch()
  }

  const action = (id: string, a: "sleep" | "wake" | "start" | "restart") =>
    run(id, async () => {
      const t0 = Date.now()
      await apiSend("POST", `${previewPath(id)}/${a}`)
      if (a === "wake") recordWake(id, (Date.now() - t0) / 1000)
    })

  const setHeader = async (header: { name: string; value: string; target: string } | null) => {
    if (!info || tab?.id === undefined) return
    await send({ type: "set-header", tabId: tab.id, host: info.host, header })
    setHeaders(await tabHeaders(tab.id))
    chrome.tabs.reload(tab.id)
  }

  const pick = (b: Backend) =>
    run(info!.id, async () => {
      if (b.own) return setHeader(null)
      const h = headerFor(b)
      if (!b.rule) {
        await apiSend("POST", "/api/routes", {
          id: info!.id,
          service: info!.current ? undefined : info!.service,
          current: info!.current || undefined,
          to: b.id,
          header: `${h.name}: ${h.value}`,
        })
      }
      if (b.look.kind === "asleep") waking.current.set(b.id, Date.now())
      await setHeader({ ...h, target: b.id })
    })

  const unpair = async () => {
    await apiSend("DELETE", "/api/pair").catch(() => undefined)
    apiOptions.token = undefined
    await forget("token")
    setToken(undefined)
    setMenu(false)
  }

  if (!boot) return <div className="h-[420px]" />

  const down = snapQ.error instanceof ApiError && snapQ.error.status !== 401
  return (
    <div className="relative flex max-h-[600px] min-h-[420px] flex-col">
      <div aria-hidden="true" className="halo pointer-events-none absolute inset-x-0 top-0 h-[260px] opacity-80" />
      <Header
        conn={paired ? (down ? "down" : live) : "unpaired"}
        menu={paired ? () => setMenu((m) => !m) : undefined}
        trouble={paired && snap && doctor.data ? trouble.length : 0}
        broken={anyBroken(trouble)}
      />
      {menu && (
        <div className="flex flex-col gap-2 border-b bg-muted/50 px-3.5 py-2.5 text-xs">
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={settings.data?.banner ?? banner}
              onChange={(e) => {
                const on = e.target.checked
                setBanner(on)
                store({ banner: on })
                // The dashboard's Settings keeps the same switch.
                apiSend("PUT", "/api/settings", { banner: on })
                  .then(() => queryClient.invalidateQueries({ queryKey: ["/api/settings"] }))
                  .catch(() => {})
              }}
            />
            Thin banner on preview pages
          </label>
          <div className="flex items-center gap-3 text-muted-foreground">
            <span className="grow">Extension {version()}</span>
            <button className="font-medium text-red-700 hover:underline dark:text-red-300" onClick={unpair}>
              Unpair this browser
            </button>
          </div>
        </div>
      )}
      {!paired ? (
        <>
          <Pair
            notice={notice}
            onPaired={async (t, id) => {
              apiOptions.token = t
              await store({ token: t })
              await chrome.storage.local.set({ pairedId: id })
              setNotice("")
              setToken(t)
            }}
          />
          <ServiceFooter />
        </>
      ) : down ? (
        <main className="flex grow flex-col gap-2 px-4 py-5 text-[13px]">
          <strong className="font-semibold">The service doesn't answer</strong>
          <p className="text-muted-foreground">{(snapQ.error as Error).message}</p>
          <p className="text-muted-foreground">
            Check <code className="font-mono text-foreground">alm plugins ls</code>; its log is <code className="font-mono text-foreground">logs/api.log</code>.
          </p>
        </main>
      ) : !snap ? (
        <main className="grow px-4 py-5 text-[13px] text-muted-foreground">Loading…</main>
      ) : (
        <>
          <div className="relative flex min-h-0 grow flex-col gap-3 overflow-y-auto px-3 pb-3">
            {info ? (
              <ThisTab
                snap={snap}
                info={info}
                active={active}
                wakeSeconds={wakeSeconds}
                busy={busy.has(info.id)}
                working={busy}
                onPick={pick}
                onClearStale={() => setHeader(null)}
                onFix={action}
                onOpen={(id, t) => openDashboard(previewPage(id, t))}
              />
            ) : null}
            {message && (
              <div role="alert" className="px-1 text-xs text-red-700 dark:text-red-300">
                {message}
              </div>
            )}
            <ShortList
              rows={list.rows}
              total={list.total}
              busy={busy}
              onOpen={(id) => openDashboard(previewPage(id))}
              onAction={action}
              onAll={() => openDashboard("/")}
            />
          </div>
          <footer className="relative border-t border-border/70 p-3">
            <button type="button" onClick={() => openDashboard(card ? previewPage(card) : "/")} className="btn btn-primary h-9 w-full justify-center">
              Open dashboard
              <ExternalLink className="size-3.5" aria-hidden="true" />
            </button>
          </footer>
        </>
      )}
    </div>
  )
}

const connLook: Record<Conn, { word: string; dot: string; text: string }> = {
  live: { word: "Live", dot: "bg-green-600", text: "text-green-700 dark:text-green-400" },
  connecting: { word: "Connecting…", dot: "bg-zinc-400 animate-pulse", text: "text-muted-foreground" },
  down: { word: "Service not answering", dot: "bg-red-600", text: "text-red-700 dark:text-red-300" },
  unpaired: { word: "Not paired", dot: "bg-zinc-400", text: "text-muted-foreground" },
}

function Header({ conn, menu, trouble, broken }: { conn: Conn; menu?: () => void; trouble: number; broken: boolean }) {
  const c = connLook[conn]
  return (
    <header className="relative flex h-12 shrink-0 items-center gap-2 pr-2 pl-3.5">
      <Logo className="size-5" />
      <strong className="grow text-sm font-semibold">alm-preview</strong>
      {/* Live is the normal case: only trouble with the connection shows. */}
      {conn !== "live" && (
        <span role="status" className={cn("flex items-center gap-1.5 text-xs", c.text)}>
          <span aria-hidden="true" className={cn("size-2 rounded-full", c.dot)} />
          {c.word}
        </span>
      )}
      {trouble > 0 && (
        <button
          type="button"
          onClick={() => openDashboard("/doctor")}
          title="Open Doctor in the dashboard"
          className={cn(
            "inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium outline-none hover:brightness-110 focus-visible:ring-2 focus-visible:ring-ring/60",
            broken ? "bg-red-100 text-red-800 dark:bg-red-400/13 dark:text-red-300" : "bg-amber-100 text-amber-800 dark:bg-amber-400/12 dark:text-amber-300",
          )}
        >
          <Stethoscope aria-hidden="true" className="size-3.5" />
          {trouble} to fix
        </button>
      )}
      {menu && (
        <button
          type="button"
          aria-label="More"
          onClick={menu}
          className="flex size-8 items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7"
        >
          <MoreHorizontal className="size-4" aria-hidden="true" />
        </button>
      )}
    </header>
  )
}

function ServiceFooter() {
  const [ok, setOk] = useState<boolean | null>(null)
  useEffect(() => {
    fetch(apiOptions.base + "/api/health", { cache: "no-store" })
      .then((r) => setOk(r.ok))
      .catch(() => setOk(false))
  }, [])
  return (
    <footer className="flex items-center gap-2 border-t px-4 py-3 text-xs text-muted-foreground">
      <span aria-hidden="true" className={cn("size-2 rounded-full", ok === null ? "bg-zinc-400" : ok ? "bg-green-600" : "bg-red-600")} />
      <span className="grow">
        {ok === null ? "Checking the service…" : ok ? "Service running" : "Service not answering"} ·{" "}
        <span className="font-mono">{apiOptions.base.replace(/^https?:\/\//, "")}</span>
      </span>
      <span>v{version()}</span>
    </footer>
  )
}

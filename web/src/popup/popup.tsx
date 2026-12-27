import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { ExternalLink, MoreHorizontal } from "lucide-react"
import { ApiError, apiOptions, apiSend, previewPath } from "@/lib/api"
import type { Settings, Snapshot } from "@/lib/api-types"
import { queryClient, signedOut, useApi } from "@/lib/query"
import { applyTheme, type Theme } from "@/lib/theme-context"
import { cn } from "@/lib/utils"
import { API, currentTab, forget, openDashboard, send, store, stored, tabHeaders, version, type Stored } from "./ext"
import { useLiveSnapshot, type Conn } from "./live"
import { findHost, headerFor, previewPage, rowOf, shortList, tabProblem, type Backend, type TabHeader } from "./logic"
import { LogoA } from "./logo"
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
  const answering = active?.target ?? info?.id
  const problem = tabProblem(snap, answering, Boolean(active))
  const list = useMemo(() => shortList(snap, info?.project, info?.id), [snap, info?.project, info?.id])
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

  const action = (id: string, a: "sleep" | "wake" | "start") =>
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
    <div className="flex max-h-[600px] min-h-[420px] flex-col">
      <Header conn={paired ? (down ? "down" : live) : "unpaired"} menu={paired ? () => setMenu((m) => !m) : undefined} />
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
          {info && (
            <ThisTab
              snap={snap}
              info={info}
              active={active}
              wakeSeconds={wakeSeconds}
              busy={busy.has(info.id)}
              onPick={pick}
              onClearStale={() => setHeader(null)}
            />
          )}
          {problem && (
            <div
              role="status"
              className={cn(
                "mx-3 mt-2.5 flex items-center gap-2 rounded-[10px] border px-2.5 py-2 text-xs",
                problem.action === "logs"
                  ? "border-red-200 bg-red-50 text-red-800 dark:border-red-900 dark:bg-red-950/50 dark:text-red-200"
                  : "border-blue-200 bg-blue-50 text-blue-800 dark:border-blue-900 dark:bg-blue-950/50 dark:text-blue-200",
              )}
            >
              <span className="min-w-0 grow truncate" title={problem.text}>
                {problem.text}
              </span>
              {problem.action === "logs" ? (
                <button className="shrink-0 font-semibold underline" onClick={() => openDashboard(previewPage(problem.id, "logs"))}>
                  View logs
                </button>
              ) : (
                <button
                  className="shrink-0 font-semibold underline disabled:opacity-60"
                  disabled={busy.has(problem.id)}
                  onClick={() => action(problem.id, "wake")}
                >
                  {busy.has(problem.id) ? "Waking…" : "Wake"}
                </button>
              )}
            </div>
          )}
          {message && (
            <div role="alert" className="mx-3 mt-2 text-xs text-red-700 dark:text-red-300">
              {message}
            </div>
          )}
          <ShortList
            rows={list.rows}
            total={list.total}
            tabProject={info?.project}
            busy={busy}
            onOpen={(id) => openDashboard(previewPage(id))}
            onAction={action}
            onAll={() => openDashboard("/")}
          />
          <footer className="flex items-center gap-2 border-t px-3 py-2.5">
            <button
              onClick={() => openDashboard(info ? previewPage(answering ?? info.id) : "/")}
              className="flex h-9 grow items-center justify-center gap-2 rounded-lg bg-indigo-600 text-[13px] font-semibold text-white outline-none hover:bg-indigo-700 focus-visible:ring-2 focus-visible:ring-ring/60"
            >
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

function Header({ conn, menu }: { conn: Conn; menu?: () => void }) {
  const c = connLook[conn]
  return (
    <header className="flex h-12 shrink-0 items-center gap-2.5 border-b pr-2 pl-3.5">
      <LogoA className="size-5" />
      <strong className="grow text-sm font-semibold">alm-preview</strong>
      <span role="status" className={cn("flex items-center gap-1.5 text-xs", c.text)}>
        <span aria-hidden="true" className={cn("size-2 rounded-full", c.dot)} />
        {c.word}
      </span>
      {menu && (
        <button aria-label="More" onClick={menu} className="flex size-8 items-center justify-center rounded-lg text-muted-foreground hover:bg-muted">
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

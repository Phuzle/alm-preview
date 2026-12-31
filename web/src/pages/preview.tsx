import { ExternalLink, Moon, Pin, Play, RotateCcw, Square, Sun, Trash2 } from "lucide-react"
import { useMemo, useState } from "react"
import { toast } from "sonner"
import { DataTable, RowHead, RowLink, Td, Th, Tr } from "@/components/app/data-table"
import { Address, Facts, IconButton, PageHeader, Panel, RefPill, Section, StatePill, Tag, type Fact } from "@/components/app/parts"
import { RemoveLeftovers } from "@/components/app/leftovers"
import { ProjectAutosleep } from "@/components/app/project-autosleep"
import { ServiceMenu } from "@/components/app/service-menu"
import { Link } from "@/components/app/router"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Skeleton } from "@/components/ui/skeleton"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { ApiError, apiSend, pagePath, previewPath } from "@/lib/api"
import type { ServiceStatus, Snapshot, Status } from "@/lib/api-types"
import { tildify } from "@/lib/group"
import { isLeftover, leftoverLine } from "@/lib/leftovers"
import { addressConfirm, confirmFor, staleWhose, providerOf, since, usersOf, usesOf, type Action } from "@/lib/preview-page"
import { queryClient, useApi } from "@/lib/query"
import type { PreviewTab } from "@/lib/routes"
import { sharedServicePath } from "@/lib/shared"
import { classify } from "@/lib/states"
import { cn } from "@/lib/utils"
import { HooksTab } from "./hooks-tab"
import { LogsView } from "./logs-view"

const tabLabel: Record<PreviewTab, string> = { services: "Services", logs: "Logs", data: "Data", hooks: "Hooks", settings: "Settings" }

function Tabs({ id, tab }: { id: string; tab: PreviewTab }) {
  return (
    <nav aria-label="Preview" className="well self-start">
      {(Object.keys(tabLabel) as PreviewTab[]).map((t) => (
        <Link key={t} to={pagePath(id, t === "services" ? undefined : t)} aria-current={tab === t ? "page" : undefined} className="seg">
          {tabLabel[t]}
        </Link>
      ))}
    </nav>
  )
}

function useAction(id: string) {
  const [busy, setBusy] = useState("")
  // label replaces "verb id…"; also are other previews' pages it changes.
  const run = async (action: string, verb: string, label?: string, also: string[] = []) => {
    setBusy(action)
    const t = toast.loading(label ?? `${verb} ${id}…`)
    try {
      const r = await apiSend<{ message: string }>("POST", `${previewPath(id)}/${action}`)
      toast.success(r.message || `${verb} ${id}: done`, { id: t })
    } catch (e) {
      toast.error((e as ApiError).message, { id: t })
    } finally {
      setBusy("")
      for (const p of [id, ...also]) queryClient.invalidateQueries({ queryKey: [previewPath(p)] })
      queryClient.invalidateQueries({ queryKey: ["/api/previews"] })
    }
  }
  return { busy, run }
}

/** A service's health or state as one word for its pill. */
function healthOf(s: ServiceStatus): string {
  if (s.done) return "done"
  if (s.failed) return `failed (${s.failed})` // a manifest service that crashed (T-20)
  if (s.state === "running" && s.health && s.health !== "none") return s.health
  return s.state
}

const SHOW = 7

function ServicesTab({ st, unknown }: { st: Status; unknown: boolean }) {
  const [all, setAll] = useState(false)
  const rows = [...(st.services ?? []), ...(st.network_only ?? [])]
  // From only says something when some service comes from another preview.
  const anyShared = Object.keys(st.shares ?? {}).length > 0
  const shown = all ? rows : rows.slice(0, SHOW)
  return (
    <div className="flex flex-col gap-3">
      {st.error && (
        <div role="alert" className="glass border-red-400/30 p-5 text-sm">
          <p className="font-medium text-red-700 dark:text-red-300">The last start failed</p>
          <pre className="mt-2 overflow-x-auto font-mono text-xs whitespace-pre-wrap text-muted-foreground">{st.error}</pre>
        </div>
      )}
      <DataTable label="Services">
        <thead>
          <tr>
            <Th width={anyShared ? "26%" : "32%"}>Service</Th>
            {anyShared && <Th width="20%">From</Th>}
            <Th width={anyShared ? "34%" : "48%"}>Address</Th>
            <Th width="12%">Health</Th>
            <Th width="8%" align="right" />
          </tr>
        </thead>
        <tbody>
          {shown.map((s) => {
            const from = providerOf(st, s.name)
            const logs = `${pagePath(st.id, "logs")}?svc=${encodeURIComponent(s.name)}`
            return (
              <Tr key={s.name} to={logs} open={s.url || undefined}>
                <RowHead>
                  <RowLink to={logs} className="text-sm">
                    {s.name}
                  </RowLink>
                  {s.public && (
                    <span className="ml-2 align-middle">
                      <Tag>public</Tag>
                    </span>
                  )}
                  {isLeftover(st.leftovers, s.container) && (
                    <span className="ml-2 align-middle">
                      <Tag>leftover</Tag>
                    </span>
                  )}
                </RowHead>
                {anyShared && (
                  <Td>
                    {from ? (
                      <RefPill to={sharedServicePath(from, st.shares?.[s.name]?.provider_service || s.name)}>{from}</RefPill>
                    ) : (
                      <span className="text-muted-foreground">this preview</span>
                    )}
                  </Td>
                )}
                <Td mono>
                  <Address url={s.url} network={s.network} block />
                </Td>
                <Td>
                  <StatePill state={unknown ? "" : healthOf(s)} />
                </Td>
                <Td align="right">{unknown ? null : <ServiceMenu st={st} s={s} logs={logs} />}</Td>
              </Tr>
            )
          })}
          {rows.length === 0 && (
            <tr>
              <td colSpan={anyShared ? 5 : 4} className="text-center text-muted-foreground">
                No services: it has no containers yet.
              </td>
            </tr>
          )}
        </tbody>
      </DataTable>
      {rows.length > SHOW && (
        <button type="button" className="link self-start px-1 text-[13px]" onClick={() => setAll(!all)} aria-expanded={all}>
          {all ? "Show fewer" : `Show all ${rows.length}`}
        </button>
      )}
    </div>
  )
}

function DataTab({ st }: { st: Status }) {
  const purge = st.hooks?.find((h) => h.name === "on_purge")
  const vols = st.volumes ?? []
  return (
    <div className="flex flex-col gap-9">
      <Section title="Volumes" count={vols.length}>
        {vols.length > 0 ? (
          <DataTable label="Volumes" size="sm" minWidth={480}>
            <thead>
              <tr>
                <Th>Volume</Th>
              </tr>
            </thead>
            <tbody>
              {vols.map((v) => (
                <tr key={v}>
                  <RowHead className="font-mono text-[13px]">{v}</RowHead>
                </tr>
              ))}
            </tbody>
          </DataTable>
        ) : (
          <Panel className="p-6 text-sm text-muted-foreground">No volumes of its own.</Panel>
        )}
      </Section>
      {purge && (
        <Section title="Data outside its volumes">
          <Panel className="flex flex-col gap-2 p-5 text-sm">
            <p className="m-0">
              When its data is deleted (Remove with data, or <span className="font-mono text-[13px]">alm pv down --volumes</span>), its manifest's on_purge hook
              runs too, for data it keeps elsewhere:
            </p>
            <code className="font-mono text-[13px]">{purge.run}</code>
          </Panel>
        </Section>
      )}
    </div>
  )
}

/** Who the project's own address shows: this one, another preview (a link), or nobody. */
function ProjectAddress({ st }: { st: Status }) {
  const host = <span className="font-mono text-[13px]">{st.project_host}</span>
  if (st.current)
    return (
      <span>
        <a href={st.current_url} target="_blank" rel="noreferrer noopener" className="link font-mono text-[13px]">
          {st.project_host}
        </a>{" "}
        <span className="text-muted-foreground">shows this one</span>
      </span>
    )
  if (st.project_holder)
    return (
      <span>
        {host} <span className="text-muted-foreground">shows</span>{" "}
        <Link to={pagePath(st.project_holder)} className="link">
          {st.project_holder}
        </Link>
      </span>
    )
  return (
    <span className="text-muted-foreground">
      Nobody holds {host}
      {st.project_stale && <> · {staleWhose(st)} link is gone</>}
    </span>
  )
}

/** "Use this one": a text button, or the reason it can't, in its tooltip. */
function UseButton({ st, busy, onUse }: { st: Status; busy: boolean; onUse: () => void }) {
  if (st.current) return null
  const button = (
    <button type="button" className="btn h-8 px-3 text-[13px] disabled:pointer-events-none disabled:opacity-40" disabled={busy || !!st.use_why} onClick={onUse}>
      <Pin className="size-[14px]" aria-hidden="true" /> Use this one
    </button>
  )
  if (!st.use_why) return button
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span className="inline-flex" tabIndex={0}>
          {button}
        </span>
      </TooltipTrigger>
      <TooltipContent>{st.use_why}</TooltipContent>
    </Tooltip>
  )
}

function SettingsTab({ st, busy, onUse }: { st: Status; busy: boolean; onUse: () => void }) {
  return (
    <div className="flex flex-col gap-5">
      <Panel className="p-6">
        <Facts
          facts={[
            { label: "Folder", value: tildify(st.dir), mono: true },
            { label: "Compose project", value: st.compose_project, mono: true },
            { label: "Branch", value: st.branch || "not a git checkout", mono: !!st.branch },
            { label: "Route rules", value: (st.rules ?? []).length },
          ]}
        />
      </Panel>
      <Panel className="flex flex-wrap items-center justify-between gap-4 p-6">
        <Facts facts={[{ label: "Address of the project", value: <ProjectAddress st={st} /> }]} />
        <UseButton st={st} busy={busy} onUse={onUse} />
      </Panel>
      <ProjectAutosleep project={st.id.split("/")[0]} />
    </div>
  )
}

export default function PreviewPage({ project, slug, tab }: { project: string; slug: string; tab: PreviewTab }) {
  const id = `${project}/${slug}`
  const path = previewPath(id)
  const status = useApi<Status>(path)
  const list = useApi<Snapshot>("/api/previews")
  const mem = useApi<Snapshot>("/api/previews?memory=1")
  const { busy, run } = useAction(id)
  const [ask, setAsk] = useState<Action | null>(null)
  const [askUse, setAskUse] = useState(false)
  const st = status.data
  const row = list.data?.previews?.find((r) => r.id === id)
  const memory = row?.memory ?? mem.data?.previews?.find((r) => r.id === id)?.memory
  const unknown = status.isError && !!st
  const state = unknown || (status.isError && !st) ? "" : (st?.state ?? row?.state)
  const look = classify(state)
  const publicUrl = st?.services?.find((s) => s.public)?.url ?? st?.services?.find((s) => s.url)?.url ?? row?.url
  const sleeping = look.kind === "asleep"
  const stopped = look.kind === "stopped" || look.kind === "down"
  const users = st ? usersOf(st) : []
  const uses = st ? usesOf(st) : []
  const logServices = useMemo(
    () =>
      [...(st?.services ?? []), ...(st?.network_only ?? [])].map((s) => ({
        name: s.name,
        state: unknown ? "" : s.state,
        health: s.health,
        done: s.done,
        failed: s.failed,
      })),
    [st, unknown],
  )
  const verbs: Record<Action, string> = { restart: "Restarting", sleep: "Putting to sleep", stop: "Stopping" }
  const act = (a: Action) => (confirmFor(a, id, users) ? setAsk(a) : run(a, verbs[a]))
  const c = ask ? confirmFor(ask, id, users) : null
  const u = st ? addressConfirm(st) : null
  const use = () => {
    if (!st) return
    run("use", "Using", `Pointing ${st.project_host} at ${id}…`, st.project_holder ? [st.project_holder] : [])
  }

  if (status.isError && status.error.status === 404) {
    return (
      <>
        <PageHeader title={`No preview ${id}`} crumbs={[{ label: "Previews", to: "/" }]} />
        <p className="-mt-5 px-1 text-sm text-muted-foreground">It may have been removed. {status.error.message}</p>
      </>
    )
  }

  const facts: Fact[] = [
    {
      label: "Address",
      mono: true,
      value: publicUrl ? (
        <a href={publicUrl} target="_blank" rel="noreferrer noopener" className="link">
          {publicUrl.replace(/^https?:\/\//, "")}
        </a>
      ) : (
        <span className="text-muted-foreground">none</span>
      ),
    },
    { label: "Commit", mono: true, value: st?.commit ?? row?.commit ?? "—" },
    {
      label: "Uses",
      value: uses.length ? (
        <span className="flex flex-wrap gap-x-3">
          {uses.map((u) => (
            <Link key={u} to={pagePath(u)} className="link">
              {u}
            </Link>
          ))}
        </span>
      ) : (
        <span className="text-muted-foreground">—</span>
      ),
    },
    { label: "Memory", mono: true, value: memory ? memory.replace(/(\d)([KMGT]?i?B)$/, "$1 $2") : <span className="text-muted-foreground">—</span> },
    { label: look.kind === "running" ? "Up since" : "Changed", value: since(st?.updated ?? row?.updated) || "—" },
  ]

  return (
    <>
      <PageHeader
        crumbs={[
          { label: "Previews", to: "/" },
          { label: project, to: `/?q=${encodeURIComponent(project)}` },
        ]}
        title={slug}
        pill={
          <>
            <StatePill state={state} />
            {(st?.current ?? row?.current) && <Tag>current</Tag>}
          </>
        }
        actions={
          <>
            {publicUrl && (
              <a href={publicUrl} target="_blank" rel="noreferrer noopener" className="btn btn-primary">
                <ExternalLink className="size-[15px]" aria-hidden="true" /> Open
              </a>
            )}
            {st && !st.current && (
              <IconButton label={`Use this one for ${st.project_host}`} disabled={!!busy} disabledWhy={st.use_why} onClick={() => setAskUse(true)}>
                <Pin />
              </IconButton>
            )}
            {stopped ? (
              <IconButton label="Start" disabled={!!busy} onClick={() => run("start", "Starting")}>
                <Play />
              </IconButton>
            ) : (
              <IconButton
                label="Restart"
                disabled={!!busy}
                disabledWhy={look.kind === "unknown" ? "States are not known" : undefined}
                onClick={() => act("restart")}
              >
                <RotateCcw />
              </IconButton>
            )}
            {sleeping ? (
              <IconButton label="Wake" disabled={!!busy} onClick={() => run("wake", "Waking")}>
                <Sun />
              </IconButton>
            ) : (
              <IconButton
                label="Sleep"
                disabled={!!busy}
                disabledWhy={stopped ? "Not running" : look.kind === "unknown" ? "States are not known" : undefined}
                onClick={() => act("sleep")}
              >
                <Moon />
              </IconButton>
            )}
            <IconButton
              label="Stop"
              disabled={!!busy}
              disabledWhy={stopped ? "Already stopped" : sleeping ? "Asleep: nothing runs" : look.kind === "unknown" ? "States are not known" : undefined}
              onClick={() => act("stop")}
            >
              <Square />
            </IconButton>
            <Link
              to={`${pagePath(id)}/remove`}
              aria-label="Remove…"
              title="Remove…"
              className="inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground hover:bg-red-500/10 hover:text-red-700 dark:hover:text-red-300 [&_svg]:size-4"
            >
              <Trash2 />
            </Link>
          </>
        }
      />
      <div className="-mt-3 flex flex-col gap-3 px-1">
        <Facts facts={facts} />
        {st && look.detail && <p className="m-0 font-mono text-xs text-muted-foreground">Docker says: {look.detail}</p>}
        {st && !unknown && (st.leftovers ?? []).length > 0 && (
          <p className="m-0 flex flex-wrap items-baseline gap-x-2 text-xs text-amber-800 dark:text-amber-300">
            <span className="min-w-0 truncate" title={leftoverLine(st.leftovers ?? [])}>
              {leftoverLine(st.leftovers ?? [])}
            </span>
            <RemoveLeftovers id={id} items={st.leftovers ?? []} />
          </p>
        )}
        {status.isError && st && (
          <p role="alert" className="m-0 text-xs text-amber-700 dark:text-amber-300">
            States are not known right now: {status.error.message}
          </p>
        )}
      </div>
      <Tabs id={id} tab={tab} />
      <div className={cn("-mt-3 flex flex-col gap-3")}>
        {!st && status.isPending && <Skeleton className="h-[300px] rounded-[18px]" aria-label="Loading" />}
        {!st && status.isError && (
          <div role="alert" className="glass border-amber-400/30 p-5 text-sm">
            Not known: {status.error.message}
          </div>
        )}
        {tab === "logs" && <LogsView key={id} id={id} apiPath={path} services={logServices} resting={sleeping || stopped} />}
        {st && tab === "services" && <ServicesTab st={st} unknown={unknown} />}
        {st && tab === "data" && <DataTab st={st} />}
        {st && tab === "hooks" && <HooksTab st={st} />}
        {st && tab === "settings" && <SettingsTab st={st} busy={!!busy} onUse={() => setAskUse(true)} />}
      </div>
      <AlertDialog open={!!ask} onOpenChange={(o) => !o && setAsk(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{c?.title}</AlertDialogTitle>
            <AlertDialogDescription>{c?.body}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (ask) run(ask, verbs[ask])
                setAsk(null)
              }}
            >
              {c?.button}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      <AlertDialog open={askUse} onOpenChange={setAskUse}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{u?.title}</AlertDialogTitle>
            <AlertDialogDescription>{u?.body}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                use()
                setAskUse(false)
              }}
            >
              {u?.button}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

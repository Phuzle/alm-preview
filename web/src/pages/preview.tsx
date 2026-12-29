import { ExternalLink, Moon, Play, RotateCcw, ScrollText, Square, Sun, Trash2 } from "lucide-react"
import { useMemo, useState } from "react"
import { toast } from "sonner"
import { DataTable, RowHead, RowLink, Td, Th, Tr } from "@/components/app/data-table"
import { Facts, IconButton, PageHeader, Panel, RefPill, Section, StatePill, Tag, type Fact } from "@/components/app/parts"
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
import { ApiError, apiSend, pagePath, previewPath } from "@/lib/api"
import type { ServiceStatus, Snapshot, Status } from "@/lib/api-types"
import { tildify } from "@/lib/group"
import { confirmFor, hookLast, providerOf, since, usersOf, usesOf, type Action } from "@/lib/preview-page"
import { queryClient, useApi } from "@/lib/query"
import type { PreviewTab } from "@/lib/routes"
import { sharedServicePath } from "@/lib/shared"
import { classify } from "@/lib/states"
import { cn } from "@/lib/utils"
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
  const run = async (action: string, verb: string) => {
    setBusy(action)
    const t = toast.loading(`${verb} ${id}…`)
    try {
      const r = await apiSend<{ message: string }>("POST", `${previewPath(id)}/${action}`)
      toast.success(r.message || `${verb} ${id}: done`, { id: t })
    } catch (e) {
      toast.error((e as ApiError).message, { id: t })
    } finally {
      setBusy("")
      queryClient.invalidateQueries({ queryKey: [previewPath(id)] })
      queryClient.invalidateQueries({ queryKey: ["/api/previews"] })
    }
  }
  return { busy, run }
}

/** A service's health or state as one word for its pill. */
function healthOf(s: ServiceStatus): string {
  if (s.state === "running" && s.health && s.health !== "none") return s.health
  return s.state
}

const SHOW = 7

function ServicesTab({ st, unknown }: { st: Status; unknown: boolean }) {
  const [all, setAll] = useState(false)
  const rows = [...(st.services ?? []), ...(st.network_only ?? [])]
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
            <Th width="26%">Service</Th>
            <Th width="20%">From</Th>
            <Th width="34%">Address</Th>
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
                </RowHead>
                <Td>
                  {from ? (
                    <RefPill to={sharedServicePath(from, st.shares?.[s.name]?.provider_service || s.name)}>{from}</RefPill>
                  ) : (
                    <span className="text-muted-foreground">this preview</span>
                  )}
                </Td>
                <Td mono>
                  {s.url ? (
                    <a href={s.url} target="_blank" rel="noreferrer noopener" className="link block truncate">
                      {s.url.replace(/^https?:\/\//, "")}
                    </a>
                  ) : (
                    <span className="font-sans text-muted-foreground">network only</span>
                  )}
                </Td>
                <Td>
                  <StatePill state={unknown ? "" : healthOf(s)} />
                </Td>
                <Td align="right">
                  <Link
                    to={logs}
                    aria-label={`Logs of ${s.name}`}
                    title="Logs"
                    className="inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7 hover:text-foreground [&_svg]:size-4"
                  >
                    <ScrollText />
                  </Link>
                </Td>
              </Tr>
            )
          })}
          {rows.length === 0 && (
            <tr>
              <td colSpan={5} className="text-center text-muted-foreground">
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

function HooksTab({ st }: { st: Status }) {
  const hooks = st.hooks ?? []
  const attached = (st.consumers ?? []).filter((c) => c.attached || c.hook_error)
  if (hooks.length === 0) return <Panel className="p-6 text-sm text-muted-foreground">Its manifest has no hooks.</Panel>
  return (
    <div className="flex flex-col gap-9">
      <DataTable label="Hooks" minWidth={640}>
        <thead>
          <tr>
            <Th width="18%">Hook</Th>
            <Th width="42%">Runs</Th>
            <Th width="40%">Last run</Th>
          </tr>
        </thead>
        <tbody>
          {hooks.map((h) => (
            <tr key={h.name}>
              <RowHead className="font-mono text-[13px]">{h.name}</RowHead>
              <Td mono>{h.run}</Td>
              <Td muted>{hookLast(h, st)}</Td>
            </tr>
          ))}
        </tbody>
      </DataTable>
      {attached.length > 0 && (
        <Section title="Used by" count={attached.length}>
          <DataTable label="on_attach runs" size="sm" minWidth={560}>
            <thead>
              <tr>
                <Th width="40%">Preview</Th>
                <Th width="25%">Service</Th>
                <Th width="35%">on_attach</Th>
              </tr>
            </thead>
            <tbody>
              {attached.map((c) => (
                <Tr key={c.consumer + c.provider_service} to={pagePath(c.consumer)}>
                  <RowHead>
                    <RowLink to={pagePath(c.consumer)} className="text-sm">
                      {c.consumer}
                    </RowLink>
                  </RowHead>
                  <Td mono>{c.provider_service}</Td>
                  <Td>
                    {c.hook_error ? (
                      <span className="text-red-700 dark:text-red-300" title={c.hook_error}>
                        Failed
                      </span>
                    ) : (
                      <span className="text-muted-foreground">ran {c.attached ? new Date(c.attached).toLocaleString() : ""}</span>
                    )}
                  </Td>
                </Tr>
              ))}
            </tbody>
          </DataTable>
        </Section>
      )}
    </div>
  )
}

function SettingsTab({ st }: { st: Status }) {
  return (
    <div className="flex flex-col gap-5">
      <Panel className="p-6">
        <Facts
          facts={[
            { label: "Folder", value: tildify(st.dir), mono: true },
            { label: "Compose project", value: st.compose_project, mono: true },
            { label: "Branch", value: st.branch || "none", mono: true },
            { label: "Address of the project", value: st.current ? (st.current_url ?? "this one") : "another preview", mono: true },
            { label: "Route rules", value: (st.rules ?? []).length },
          ]}
        />
      </Panel>
      <p className="px-1 text-[13px] text-muted-foreground">
        Autosleep and wiring come to this tab later. Until then: <span className="font-mono">alm pv autosleep</span>.
      </p>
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
    () => [...(st?.services ?? []), ...(st?.network_only ?? [])].map((s) => ({ name: s.name, state: unknown ? "" : s.state, health: s.health })),
    [st, unknown],
  )
  const verbs: Record<Action, string> = { restart: "Restarting", sleep: "Putting to sleep", stop: "Stopping" }
  const act = (a: Action) => (confirmFor(a, id, users) ? setAsk(a) : run(a, verbs[a]))
  const c = ask ? confirmFor(ask, id, users) : null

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
        {st && tab === "settings" && <SettingsTab st={st} />}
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
    </>
  )
}

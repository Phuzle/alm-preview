import { ExternalLink, Moon, Play, Square, Sun, Trash2 } from "lucide-react"
import { useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Link } from "@/components/app/router"
import { StateBadge, StateDot } from "@/components/app/state"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, apiSend, pagePath, previewPath } from "@/lib/api"
import type { Snapshot, Status } from "@/lib/api-types"
import { tildify } from "@/lib/group"
import { queryClient, useApi } from "@/lib/query"
import { classify } from "@/lib/states"
import { cn } from "@/lib/utils"
import { LogsView } from "./logs-view"

type Tab = "overview" | "logs" | "settings"

function Tabs({ id, tab }: { id: string; tab: Tab }) {
  const items: [Tab, string][] = [
    ["overview", "Overview"],
    ["logs", "Logs"],
    ["settings", "Settings"],
  ]
  return (
    <nav aria-label="Preview" className="flex gap-5 border-b">
      {items.map(([t, label]) => (
        <Link
          key={t}
          to={pagePath(id, t === "overview" ? undefined : t)}
          aria-current={tab === t ? "page" : undefined}
          className={cn(
            "-mb-px inline-flex h-10 items-center border-b-2 border-transparent px-0.5 text-[13px] text-muted-foreground no-underline hover:text-foreground",
            tab === t && "border-brand text-foreground",
          )}
        >
          {label}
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

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <dt className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">{label}</dt>
      <dd className="min-w-0 truncate font-mono text-xs">{children}</dd>
    </div>
  )
}

function Overview({ st, unknown }: { st: Status; unknown: boolean }) {
  const shares = Object.entries(st.shares ?? {})
  return (
    <div className="flex flex-col gap-5">
      {st.error && (
        <div role="alert" className="rounded-xl border border-red-300 bg-red-50 p-4 text-sm dark:border-red-900 dark:bg-red-950/30">
          <p className="font-medium text-red-800 dark:text-red-200">The last start failed</p>
          <pre className="mt-2 overflow-x-auto font-mono text-xs whitespace-pre-wrap text-red-900 dark:text-red-200/90">{st.error}</pre>
        </div>
      )}
      <section aria-labelledby="svc-h" className="flex flex-col gap-2.5">
        <h2 id="svc-h" className="text-sm font-semibold">
          Services
        </h2>
        <div className="grid grid-cols-[repeat(auto-fill,minmax(260px,1fr))] gap-2.5">
          {(st.services ?? []).map((s) => {
            const look = unknown
              ? classify("")
              : s.health === "unhealthy"
                ? classify("unhealthy")
                : s.state === "running"
                  ? classify("running")
                  : s.state === "missing"
                    ? { kind: "stopped" as const, word: "Missing", detail: "" }
                    : classify(s.state === "exited" ? "stopped" : s.state)
            return (
              <div key={s.name} className="flex flex-col gap-1.5 rounded-xl border bg-card px-3 py-2.5">
                <div className="flex items-center gap-2 text-[13px] font-semibold">
                  <StateDot kind={look.kind} className="size-[7px]" />
                  <span className="grow truncate">{s.name}</span>
                  {s.health && s.health !== "none" && <span className="text-[11px] font-normal text-muted-foreground">{s.health}</span>}
                  <StateBadge look={look} />
                </div>
                {s.url ? (
                  <a
                    href={s.url}
                    target="_blank"
                    rel="noreferrer noopener"
                    className="truncate font-mono text-[11px] text-indigo-700 hover:underline dark:text-indigo-300"
                  >
                    {s.url.replace(/^https?:\/\//, "")}
                  </a>
                ) : (
                  <span className="font-mono text-[11px] text-muted-foreground">internal</span>
                )}
                <div className="flex gap-3 text-[11px] text-muted-foreground">
                  <span>link {s.link}</span>
                  {s.host_port && <span>port {s.host_port}</span>}
                  {s.public && <span>public</span>}
                </div>
              </div>
            )
          })}
        </div>
      </section>
      {(shares.length > 0 || (st.consumers ?? []).length > 0) && (
        <section aria-labelledby="sh-h" className="flex flex-col gap-2">
          <h2 id="sh-h" className="text-sm font-semibold">
            Shared services
          </h2>
          <ul className="flex flex-col gap-1 text-[13px]">
            {shares.map(([name, sh]) => (
              <li key={name}>
                <span className="font-mono">{name}</span> comes from{" "}
                <Link to={pagePath(sh.provider)} className="text-indigo-700 dark:text-indigo-300">
                  {sh.provider}
                </Link>
                {sh.hook_error && <span className="text-red-700 dark:text-red-300"> (its on_attach failed: {sh.hook_error})</span>}
              </li>
            ))}
            {(st.consumers ?? []).map((c) => (
              <li key={c.consumer + c.service}>
                <Link to={pagePath(c.consumer)} className="text-indigo-700 dark:text-indigo-300">
                  {c.consumer}
                </Link>{" "}
                uses its <span className="font-mono">{c.provider_service}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
      {(st.other_containers ?? []).length > 0 && <p className="text-xs text-muted-foreground">Other containers: {(st.other_containers ?? []).join(", ")}</p>}
    </div>
  )
}

function SettingsTab({ st }: { st: Status }) {
  return (
    <div className="flex max-w-3xl flex-col gap-5">
      <dl className="grid grid-cols-1 gap-4 rounded-xl border bg-card p-4 sm:grid-cols-2">
        <Field label="Folder">{tildify(st.dir)}</Field>
        <Field label="Compose project">{st.compose_project}</Field>
        <Field label="Branch">{st.branch || "none"}</Field>
        <Field label="Commit">{st.commit || "none"}</Field>
        <Field label="Address of the project">{st.current ? (st.current_url ?? "this one") : "another preview"}</Field>
        <Field label="Volumes">{(st.volumes ?? []).length ? (st.volumes ?? []).join(", ") : "none"}</Field>
        <Field label="Updated">{new Date(st.updated).toLocaleString()}</Field>
        <Field label="Route rules">{(st.rules ?? []).length}</Field>
      </dl>
      <p className="text-xs text-muted-foreground">
        Autosleep and wiring come to this tab later. Until then: <span className="font-mono">alm pv autosleep</span>. To remove this preview:{" "}
        <Link to={`${pagePath(st.id)}/remove`} className="text-red-700 dark:text-red-300">
          Remove…
        </Link>
      </p>
    </div>
  )
}

export default function PreviewPage({ project, slug, tab }: { project: string; slug: string; tab: Tab }) {
  const id = `${project}/${slug}`
  const path = previewPath(id)
  const status = useApi<Status>(path)
  const list = useApi<Snapshot>("/api/previews")
  const { busy, run } = useAction(id)
  const st = status.data
  const row = list.data?.previews?.find((r) => r.id === id)
  const unknown = status.isError && !!st
  const look = unknown || (status.isError && !st) ? classify("") : classify(st?.state ?? row?.state)
  const publicUrl = st?.services?.find((s) => s.public)?.url ?? st?.services?.find((s) => s.url)?.url ?? row?.url ?? Object.values(row?.urls ?? {})[0]
  const sleeping = look.kind === "asleep"
  const stopped = look.kind === "stopped" || look.kind === "down"

  if (status.isError && status.error.status === 404) {
    return (
      <div className="flex flex-col gap-3">
        <Crumbs project={project} slug={slug} />
        <h1 className="text-xl font-semibold">No preview {id}</h1>
        <p className="text-sm text-muted-foreground">It may have been removed. {status.error.message}</p>
        <Link to="/" className="text-sm text-indigo-700 dark:text-indigo-300">
          All previews
        </Link>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-4">
      <Crumbs project={project} slug={slug} />
      <header className="flex flex-wrap items-center gap-3">
        <StateDot kind={look.kind} className="size-[11px]" />
        <h1 className="text-[26px] font-bold tracking-tight">{slug}</h1>
        <StateBadge look={look} />
        {(st?.current ?? row?.current) && (
          <span className="rounded-full bg-indigo-100 px-2 text-[11px] font-semibold text-indigo-700 dark:bg-indigo-900/60 dark:text-indigo-200">current</span>
        )}
        <span className="grow" />
        {publicUrl && (
          <Button asChild size="sm">
            <a href={publicUrl} target="_blank" rel="noreferrer noopener">
              <ExternalLink /> Open
            </a>
          </Button>
        )}
        {sleeping ? (
          <Button variant="outline" size="sm" disabled={!!busy} onClick={() => run("wake", "Waking")}>
            <Sun /> Wake
          </Button>
        ) : (
          !stopped && (
            <Button variant="outline" size="sm" disabled={!!busy || look.kind === "unknown"} onClick={() => run("sleep", "Putting to sleep")}>
              <Moon /> Sleep
            </Button>
          )
        )}
        {stopped ? (
          <Button variant="outline" size="sm" disabled={!!busy} onClick={() => run("start", "Starting")}>
            <Play /> Start
          </Button>
        ) : (
          <Button variant="outline" size="sm" disabled={!!busy || look.kind === "unknown" || sleeping} onClick={() => run("stop", "Stopping")}>
            <Square /> Stop
          </Button>
        )}
        <Button variant="outline" size="sm" asChild className="text-red-700 dark:text-red-300">
          <Link to={`${pagePath(id)}/remove`}>
            <Trash2 /> Remove…
          </Link>
        </Button>
      </header>
      <p className="-mt-2 flex flex-wrap gap-x-4 font-mono text-xs text-muted-foreground">
        <span>{[st?.branch ?? row?.branch, st?.commit ?? row?.commit, row?.memory].filter(Boolean).join(" · ")}</span>
        {look.detail && <span>Docker says: {look.detail}</span>}
      </p>
      {status.isError && st && (
        <p role="alert" className="text-xs text-amber-700 dark:text-amber-300">
          States are not known right now: {status.error.message}
        </p>
      )}
      <Tabs id={id} tab={tab} />
      {!st && status.isPending && <Skeleton className="h-48 rounded-xl" />}
      {!st && status.isError && (
        <p role="alert" className="rounded-xl border border-amber-300 p-4 text-sm text-amber-800 dark:border-amber-900 dark:text-amber-200">
          Not known: {status.error.message}
        </p>
      )}
      {tab === "logs" && <LogsView key={id} id={id} apiPath={path} services={(st?.services ?? []).map((s) => s.name)} />}
      {st && tab === "overview" && <Overview st={st} unknown={unknown} />}
      {st && tab === "settings" && <SettingsTab st={st} />}
    </div>
  )
}

function Crumbs({ project, slug }: { project: string; slug: string }) {
  return (
    <nav aria-label="Breadcrumb" className="flex items-center gap-2 text-[13px] text-muted-foreground">
      <Link to="/" className="text-muted-foreground no-underline hover:text-foreground">
        Previews
      </Link>
      <span aria-hidden="true">/</span>
      <Link to={`/?q=${encodeURIComponent(project)}`} className="text-muted-foreground no-underline hover:text-foreground">
        {project}
      </Link>
      <span aria-hidden="true">/</span>
      <span className="text-foreground">{slug}</span>
    </nav>
  )
}

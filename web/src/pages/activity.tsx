import { useEffect } from "react"
import { Link } from "@/components/app/router"
import { Skeleton } from "@/components/ui/skeleton"
import type { Activity, ActivityList } from "@/lib/api-types"
import { pagePath } from "@/lib/api"
import { ago, describe, isShared, split, took, who } from "@/lib/activity"
import { useApi } from "@/lib/query"
import { useNow } from "@/lib/use-now"
import { cn } from "@/lib/utils"

const outcomeLook: Record<string, [word: string, cls: string]> = {
  running: ["Running", "text-indigo-700 bg-indigo-100 dark:text-indigo-200 dark:bg-indigo-900/50"],
  ok: ["Done", "text-green-700 bg-green-100 dark:text-green-300 dark:bg-green-900/40"],
  failed: ["Failed", "text-red-700 bg-red-100 dark:text-red-300 dark:bg-red-900/40"],
}

function Outcome({ outcome }: { outcome: string }) {
  const [word, cls] = outcomeLook[outcome] ?? [outcome, outcomeLook.ok[1]]
  return <span className={cn("inline-flex h-5 shrink-0 items-center rounded-full px-2 text-[11px] font-semibold", cls)}>{word}</span>
}

/** A preview's ID links to its page; a shared service's name to Shared services. */
function Target({ a }: { a: Activity }) {
  const to = isShared(a.kind) ? "/shared" : a.target.includes("/") ? pagePath(a.target) : null
  if (!to) return <span className="font-mono">{a.target}</span>
  return (
    <Link to={to} className="font-mono text-indigo-700 underline-offset-2 hover:underline dark:text-indigo-300">
      {a.target}
    </Link>
  )
}

function Row({ a, now, focused }: { a: Activity; now: number; focused: boolean }) {
  const running = a.outcome === "running"
  return (
    <li
      id={`a-${a.id}`}
      className={cn(
        "flex scroll-mt-20 flex-col gap-1.5 px-4 py-3",
        running && "bg-indigo-50/60 dark:bg-indigo-950/30",
        focused && "ring-2 ring-indigo-400 ring-inset",
      )}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span
          aria-hidden="true"
          className={cn("size-2 shrink-0 rounded-full", running ? "animate-pulse bg-indigo-400" : a.outcome === "failed" ? "bg-red-500" : "bg-green-500")}
        />
        <span className="text-sm font-medium" title={a.title || undefined}>
          {describe(a)}
        </span>
        <Outcome outcome={a.outcome} />
        <span className="grow" />
        <span className="text-xs text-muted-foreground tabular-nums" title={new Date(a.started).toLocaleString()}>
          {running ? `for ${took(a, now)}` : `${ago(a.finished ?? a.started, now)} · took ${took(a, now)}`}
        </span>
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 pl-5 text-xs text-muted-foreground">
        <Target a={a} />
        <span>{who(a.who)}</span>
      </div>
      {running && (
        <p className="truncate pl-5 font-mono text-xs text-indigo-800 dark:text-indigo-200" aria-live="polite">
          {a.progress || "Working…"}
        </p>
      )}
      {a.outcome === "failed" && a.error && <p className="pl-5 font-mono text-xs break-words text-red-700 dark:text-red-300">{a.error}</p>}
      {a.outcome === "ok" && a.message && <p className="pl-5 text-xs break-words text-muted-foreground">{a.message}</p>}
    </li>
  )
}

function Section({ title, children, empty }: { title: string; children: React.ReactNode[]; empty: string }) {
  return (
    <section className="flex flex-col gap-2">
      <h2 className="text-sm font-medium text-muted-foreground">{title}</h2>
      {children.length === 0 ? (
        <p className="rounded-xl border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">{empty}</p>
      ) : (
        <ul className="flex flex-col divide-y overflow-hidden rounded-xl border bg-card">{children}</ul>
      )}
    </section>
  )
}

export default function ActivityPage() {
  const list = useApi<ActivityList>("/api/activity")
  const { running, done } = split(list.data?.entries)
  const now = useNow(running.length > 0)
  const focus = decodeURIComponent(window.location.hash.replace(/^#a-/, ""))
  useEffect(() => {
    if (focus && list.data) document.getElementById(`a-${focus}`)?.scrollIntoView({ block: "center" })
  }, [focus, list.data])
  return (
    <div className="flex max-w-3xl flex-col gap-5">
      <div className="flex flex-col gap-1">
        <h1 className="text-xl font-semibold">Activity</h1>
        <p className="text-sm text-muted-foreground">
          Long actions run in the service, so closing this page or the popup doesn't stop them. The list lasts while the service runs (the last 200).
        </p>
      </div>
      {list.isPending ? (
        <Skeleton className="h-40 rounded-xl" />
      ) : list.isError ? (
        <p
          role="alert"
          className="rounded-xl border border-red-300 bg-red-50 px-4 py-3 text-sm text-red-800 dark:border-red-900 dark:bg-red-950/40 dark:text-red-200"
        >
          Activity isn't known: {list.error.message}
        </p>
      ) : (
        <>
          <Section title={running.length ? `Running (${running.length})` : "Running"} empty="Nothing is running.">
            {running.map((a) => (
              <Row key={a.id} a={a} now={now} focused={a.id === focus} />
            ))}
          </Section>
          <Section title="History" empty="No actions yet since the service started.">
            {done.map((a) => (
              <Row key={a.id} a={a} now={now} focused={a.id === focus} />
            ))}
          </Section>
        </>
      )}
    </div>
  )
}

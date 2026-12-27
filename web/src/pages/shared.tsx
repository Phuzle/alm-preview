import { Loader2, Moon, RotateCw, Sun } from "lucide-react"
import { useEffect, useState } from "react"
import { toast } from "sonner"
import { Link } from "@/components/app/router"
import { StateBadge, StateDot } from "@/components/app/state"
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
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, apiSend, pagePath } from "@/lib/api"
import type { LongStarted, SharedService } from "@/lib/api-types"
import { queryClient, useApi } from "@/lib/query"
import { actions, activeUsers, confirmText, serviceLook, type SharedAction } from "@/lib/shared"
import { classify } from "@/lib/states"
import { useLongAction } from "@/lib/use-long"

const icon: Record<SharedAction, React.ReactNode> = { sleep: <Moon />, wake: <Sun />, restart: <RotateCw /> }
const label: Record<SharedAction, string> = { sleep: "Sleep", wake: "Wake", restart: "Restart" }
const key = (s: SharedService) => `${s.provider} ${s.service}`
const sharedPath = (s: SharedService, a: SharedAction) =>
  `/api/shared/${s.provider.split("/").map(encodeURIComponent).join("/")}/${encodeURIComponent(s.service)}/${a}`

/** Follows one running action and says when it ends. */
function Running({ id, onEnd }: { id: string; onEnd: () => void }) {
  const a = useLongAction(id)
  useEffect(() => {
    const d = a.data
    if (!d || d.outcome === "running") return
    if (d.outcome === "ok") toast.success((d.message ?? "").split("\n")[0] || d.title || "Done")
    else toast.error(`${d.title ?? d.kind}: ${d.error ?? "failed"}`)
    queryClient.invalidateQueries({ queryKey: ["/api/shared"] })
    queryClient.invalidateQueries({ queryKey: ["/api/previews"] })
    onEnd()
  }, [a.data, onEnd])
  return (
    <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground" aria-live="polite">
      <Loader2 className="size-3.5 animate-spin" /> {a.data?.title ?? "Working"}…
    </span>
  )
}

function Card({ s, busy, onAsk, onEnd }: { s: SharedService; busy?: string; onAsk: (a: SharedAction) => void; onEnd: () => void }) {
  const look = serviceLook(s)
  const users = s.users ?? []
  const acts = actions(s)
  return (
    <article aria-label={`${s.service} of ${s.provider}`} className="flex flex-col gap-3 rounded-xl border bg-card p-4">
      <header className="flex flex-wrap items-center gap-2.5">
        <StateDot kind={look.kind} />
        <h2 className="text-[15px] font-semibold">{s.service}</h2>
        <span className="text-[13px] text-muted-foreground">
          of{" "}
          <Link to={pagePath(s.provider)} className="text-indigo-700 dark:text-indigo-300">
            {s.provider}
          </Link>
        </span>
        <StateBadge look={look} />
        <span className="grow" />
        {busy ? (
          <Running id={busy} onEnd={onEnd} />
        ) : (
          acts.map(({ action, disabled }) => (
            <Button key={action} variant="outline" size="sm" disabled={!!disabled} title={disabled || undefined} onClick={() => onAsk(action)}>
              {icon[action]} {label[action]}
            </Button>
          ))
        )}
      </header>
      <p className="-mt-1 flex flex-wrap gap-x-4 font-mono text-[11px] text-muted-foreground">
        {s.url && (
          <a href={s.url} target="_blank" rel="noreferrer noopener" className="text-indigo-700 hover:underline dark:text-indigo-300">
            {s.url.replace(/^https?:\/\//, "")}
          </a>
        )}
        {s.alias && <span>on Docker's network as {s.alias}</span>}
        {look.detail && <span>Docker says: {look.detail}</span>}
        <span>preview: {classify(s.provider_state).word.toLowerCase()}</span>
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <section aria-label="Used by" className="flex flex-col gap-1.5">
          <h3 className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">Used by</h3>
          {users.length === 0 && (s.wired ?? []).length === 0 ? (
            <p className="text-[13px] text-muted-foreground">No preview uses it.</p>
          ) : (
            <ul className="flex flex-col gap-1 text-[13px]">
              {users.map((u) => (
                <li key={u.id + u.service} className="flex flex-wrap items-center gap-2">
                  <Link to={pagePath(u.id)} className="text-indigo-700 dark:text-indigo-300">
                    {u.id}
                  </Link>
                  <span className="text-muted-foreground">
                    as its <span className="font-mono">{u.service}</span> ({u.stub || "forwarder"})
                  </span>
                  <StateBadge look={classify(u.state)} />
                  {u.hook_error && <span className="w-full text-xs text-red-700 dark:text-red-300">Its on_attach failed: {u.hook_error}</span>}
                </li>
              ))}
              {(s.wired ?? []).map((w) => (
                <li key={"w" + w}>
                  <Link to={pagePath(w)} className="text-indigo-700 dark:text-indigo-300">
                    {w}
                  </Link>{" "}
                  <span className="text-muted-foreground">is wired to {s.provider}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
        <section aria-label="If it sleeps or stops" className="flex flex-col gap-1.5">
          <h3 className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">If it sleeps or stops</h3>
          {(s.breaks ?? []).length === 0 ? (
            <p className="text-[13px] text-muted-foreground">Nothing breaks: no running preview depends on it.</p>
          ) : (
            <ul className="flex list-disc flex-col gap-1 pl-4 text-[13px]">
              {(s.breaks ?? []).map((b) => (
                <li key={b}>{b}</li>
              ))}
            </ul>
          )}
          {s.sleep_refused && <p className="text-xs text-muted-foreground">It can't sleep: {s.sleep_refused}.</p>}
        </section>
      </div>
    </article>
  )
}

export default function SharedPage() {
  const shared = useApi<SharedService[]>("/api/shared")
  const [ask, setAsk] = useState<{ s: SharedService; a: SharedAction } | null>(null)
  const [busy, setBusy] = useState<Record<string, string>>({})

  const run = async (s: SharedService, a: SharedAction) => {
    try {
      const r = await apiSend<LongStarted>("POST", sharedPath(s, a))
      setBusy((b) => ({ ...b, [key(s)]: r.action }))
    } catch (e) {
      toast.error((e as ApiError).message)
    }
  }

  const rows = shared.data ?? []
  const c = ask ? confirmText(ask.s, ask.a) : null
  return (
    <div className="flex max-w-4xl flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h1 className="text-xl font-semibold">Shared services</h1>
        <p className="text-sm text-muted-foreground">
          Services one preview runs for others (<span className="font-mono">alm pv up --share</span>): who uses each, and what breaks if it sleeps or stops.
        </p>
      </div>
      {shared.isPending && <Skeleton className="h-40 rounded-xl" />}
      {shared.isError && (
        <p role="alert" className="rounded-xl border border-amber-300 p-4 text-sm text-amber-800 dark:border-amber-900 dark:text-amber-200">
          Not known: {shared.error.message}
        </p>
      )}
      {shared.data && rows.length === 0 && (
        <p className="rounded-xl border p-4 text-sm text-muted-foreground">
          No preview shares a service. A manifest marks one <span className="font-mono">shareable</span>, and another preview takes it with{" "}
          <span className="font-mono">alm pv up --share SERVICE=PROJECT/SLUG</span>.
        </p>
      )}
      {rows.some((s) => s.state === "not known") && (
        <p role="alert" className="text-xs text-amber-700 dark:text-amber-300">
          Docker doesn't answer, so states are not known.
        </p>
      )}
      {rows.map((s) => (
        <Card
          key={key(s)}
          s={s}
          busy={busy[key(s)]}
          onAsk={(a) => setAsk({ s, a })}
          onEnd={() =>
            setBusy((b) => {
              const n = { ...b }
              delete n[key(s)]
              return n
            })
          }
        />
      ))}
      <AlertDialog open={!!ask} onOpenChange={(o) => !o && setAsk(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{c?.title}</AlertDialogTitle>
            <AlertDialogDescription>{c?.body}</AlertDialogDescription>
          </AlertDialogHeader>
          {ask && activeUsers(ask.s).length > 0 && ask.a !== "wake" && (ask.s.breaks ?? []).length > 0 && (
            <ul className="flex list-disc flex-col gap-1 pl-4 text-[13px]">
              {(ask.s.breaks ?? []).map((b) => (
                <li key={b}>{b}</li>
              ))}
            </ul>
          )}
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (ask) run(ask.s, ask.a)
                setAsk(null)
              }}
            >
              {c?.button}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

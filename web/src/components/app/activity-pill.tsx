import type { ActivityList } from "@/lib/api-types"
import { activityPath, describe, took } from "@/lib/activity"
import { useApi } from "@/lib/query"
import { useNow } from "@/lib/use-now"
import { Link } from "./router"

/** The top bar's pill: the oldest running action, linking to it. */
export function ActivityPill() {
  const list = useApi<ActivityList>("/api/activity")
  const running = (list.data?.entries ?? []).filter((a) => a.outcome === "running")
  const now = useNow(running.length > 0)
  if (running.length === 0) return null
  const a = running[0]
  const more = running.length > 1 ? ` +${running.length - 1}` : ""
  return (
    <Link
      to={activityPath(a.id)}
      title={a.progress || undefined}
      className="inline-flex max-w-72 shrink-0 items-center gap-2 rounded-full border border-indigo-300 px-2.5 py-1 text-xs text-indigo-700 no-underline hover:bg-indigo-50 dark:border-indigo-900 dark:text-indigo-200 dark:hover:bg-indigo-950/60"
    >
      <span aria-hidden="true" className="size-[7px] shrink-0 animate-pulse rounded-full bg-indigo-400" />
      <span className="truncate">
        {describe(a, true)} {took(a, now)}
      </span>
      {more && <span className="shrink-0 text-indigo-500 dark:text-indigo-300">{more}</span>}
    </Link>
  )
}

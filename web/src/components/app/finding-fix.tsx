// A Doctor finding's fix on one object, as a button: the Doctor page's rows
// and the Overview's cards use this one, so both ask the same confirms and
// meet the same refusals (T-20 leftovers, T-21 delete data, T-22 approve
// and remove, T-28 run a hook again). `wordy` says what it does with
// numbers ("Delete 1.6 GB…", "Remove 2 containers…"), for the Overview.

import { DeleteData } from "@/components/app/delete-data"
import { ApproveManifest } from "@/components/app/doctor-fixes"
import { RemoveLeftovers } from "@/components/app/leftovers"
import { RerunHook } from "@/components/app/rerun-hook"
import { Link } from "@/components/app/router"
import { pagePath } from "@/lib/api"
import type { Finding, Touch } from "@/lib/doctor"
import { useApi } from "@/lib/query"
import { recheck } from "@/lib/recheck"
import { orphansOf, sizeText, type StoreList } from "@/lib/stores"
import type { usePreviewAction } from "@/lib/use-preview-action"

export type Act = ReturnType<typeof usePreviewAction>

export function FindingFix({ f, t, act, wordy }: { f: Finding; t: Touch; act: Act; wordy?: boolean }) {
  if (f.cause === "orphan-data") return <DeleteOrphans t={t} wordy={wordy} />
  if (t.gone) return null
  if (f.action === "leftovers") {
    const n = (t.leftovers ?? []).length
    return (
      <RemoveLeftovers
        id={t.id}
        items={t.leftovers ?? []}
        look="small"
        label={wordy ? (n === 1 ? "Remove container…" : `Remove ${n} containers…`) : undefined}
      />
    )
  }
  if (f.action === "start")
    return (
      <button
        type="button"
        className="btn h-8 px-3 text-[13px]"
        disabled={act.busy !== ""}
        onClick={() => void act.run(t.id, "start", "Starting").then(recheck)}
      >
        {wordy ? "Start again" : "Start"}
      </button>
    )
  if (f.action === "trust") return <ApproveManifest id={t.id} label={wordy ? "Review and approve…" : undefined} />
  if (f.action === "rerun" && t.owner && t.reruns?.length)
    return <RerunHook owner={t.owner} runs={t.reruns} what={`the failed hook for ${t.id}`} text={wordy ? "Run hook again" : undefined} />
  if (f.action === "remove" || f.action === "gc")
    return (
      <Link to={`${pagePath(t.id)}/remove`} className="btn h-8 px-3 text-[13px] no-underline">
        {wordy ? "Remove…" : "Remove"}
      </Link>
    )
  return null
}

/** Restart a preview that is broken without a Doctor finding (a crashed or
 * unhealthy service): the Overview's card and Doctor's "Broken" rows. */
export function RestartBroken({ id, act }: { id: string; act: Act }) {
  return (
    <button
      type="button"
      className="btn h-8 px-3 text-[13px]"
      disabled={act.busy !== ""}
      onClick={() => void act.run(id, "restart", "Restarting").then(recheck)}
    >
      Restart
    </button>
  )
}

/** Delete the volumes a "Data nobody owns" row stands for (T-21). */
function DeleteOrphans({ t, wordy }: { t: Touch; wordy?: boolean }) {
  const list = useApi<StoreList>("/api/data")
  const stores = orphansOf(list.data?.stores, t.link)
  if (stores.length === 0) return null
  const sized = stores.every((s) => s.size !== undefined)
  const bytes = stores.reduce((n, s) => n + (s.size ?? 0), 0)
  const text = wordy ? (sized && bytes > 0 ? `Delete ${sizeText(bytes)}…` : stores.length === 1 ? "Delete…" : `Delete ${stores.length} volumes…`) : undefined
  return <DeleteData stores={stores} look="small" text={text} />
}

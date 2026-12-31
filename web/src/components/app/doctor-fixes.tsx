// Doctor's fixes as buttons (T-22). Approve a changed manifest: the
// confirm shows the diff first and approves exactly the hash it showed.
// Remove previews whose folder or branch is gone (gc): the confirm lists
// each with what goes, data included, and runs exactly that list.

import { Loader2, ShieldCheck, Trash2 } from "lucide-react"
import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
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
import { ApiError, apiGet, apiSend, previewPath } from "@/lib/api"
import type { GCPlan, TrustPlan } from "@/lib/api-types"
import { deletionLine, gcText, trimDiff, trustText } from "@/lib/doctor-fixes"
import { recheck } from "@/lib/recheck"
import { useLongAction } from "@/lib/use-long"
import { cn } from "@/lib/utils"

const busyLine = (what: string) => (
  <span className="inline-flex h-8 items-center gap-1.5 px-2 text-xs text-muted-foreground" aria-live="polite">
    <Loader2 className="size-3.5 animate-spin" /> {what}
  </span>
)

/** Approve a preview's changed manifest, after its diff. */
export function ApproveManifest({ id, label = "Approve…" }: { id: string; label?: string }) {
  const [open, setOpen] = useState(false)
  const [plan, setPlan] = useState<TrustPlan | null>(null)
  const [err, setErr] = useState("")
  const [busy, setBusy] = useState(false)

  const show = async () => {
    setOpen(true)
    setPlan(null)
    setErr("")
    try {
      setPlan(await apiGet<TrustPlan>(`${previewPath(id)}/trust`))
    } catch (e) {
      setErr((e as ApiError).message)
    }
  }
  const approve = async () => {
    if (!plan) return
    setBusy(true)
    try {
      const r = await apiSend<{ message?: string }>("POST", `${previewPath(id)}/trust`, { hash: plan.hash })
      toast.success(r.message || `Approved ${id}'s manifest`)
    } catch (e) {
      toast.error((e as ApiError).message)
    } finally {
      setBusy(false)
      await recheck()
    }
  }

  if (busy) return busyLine("Approving…")
  const c = plan ? trustText(plan) : null
  return (
    <>
      <button type="button" className="btn h-8 px-3 text-[13px]" onClick={() => void show()}>
        <ShieldCheck className="size-4" /> {label}
      </button>
      <AlertDialog open={open} onOpenChange={setOpen}>
        <AlertDialogContent className="sm:max-w-[640px]">
          <AlertDialogHeader>
            <AlertDialogTitle>{c?.title ?? `Approve ${id}'s manifest?`}</AlertDialogTitle>
            <AlertDialogDescription>{err ? `Couldn't read it: ${err}` : (c?.body ?? "Reading the manifest…")}</AlertDialogDescription>
          </AlertDialogHeader>
          {plan && (
            <pre
              aria-label="What changed"
              className="m-0 max-h-[340px] overflow-auto rounded-[10px] border border-border/70 bg-muted/40 py-2 font-mono text-xs leading-5"
            >
              {trimDiff(plan.lines).map((l, i) =>
                l === null ? (
                  <div key={i} className="px-3 text-muted-foreground">
                    ⋯
                  </div>
                ) : (
                  <div
                    key={i}
                    className={cn(
                      "px-3 whitespace-pre-wrap",
                      l.op === "+" && "bg-green-500/10 text-green-800 dark:text-green-300",
                      l.op === "-" && "bg-red-500/10 text-red-800 dark:text-red-300",
                    )}
                  >
                    <span aria-hidden="true" className="mr-2 text-muted-foreground select-none">
                      {l.op === " " ? " " : l.op}
                    </span>
                    {l.text}
                  </div>
                ),
              )}
            </pre>
          )}
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction disabled={!plan || plan.trusted} onClick={() => void approve()}>
              {plan?.trusted ? "Already approved" : (c?.button ?? "Approve")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

/** Follows gc's long action and says when it ends. */
function GCRunning({ id, onEnd }: { id: string; onEnd: () => void }) {
  const a = useLongAction(id)
  useEffect(() => {
    const d = a.data
    if (!d || d.outcome === "running") return
    if (d.outcome === "ok") toast.success((d.message ?? "").split("\n")[0] || "Removed")
    else toast.error(d.error ?? "gc failed")
    void recheck()
    onEnd()
  }, [a.data, onEnd])
  return busyLine(a.data?.progress ?? "Removing…")
}

/** Remove every preview whose folder or branch is gone, data included. */
export function CleanUpGone() {
  const [open, setOpen] = useState(false)
  const [plan, setPlan] = useState<GCPlan | null>(null)
  const [err, setErr] = useState("")
  const [running, setRunning] = useState<string | null>(null)
  const end = useCallback(() => setRunning(null), [])

  const show = async () => {
    setOpen(true)
    setPlan(null)
    setErr("")
    try {
      setPlan(await apiGet<GCPlan>("/api/gc"))
    } catch (e) {
      setErr((e as ApiError).message)
    }
  }
  const run = async () => {
    if (!plan) return
    try {
      const r = await apiSend<{ action: string }>("POST", "/api/gc", { hash: plan.hash })
      setRunning(r.action)
    } catch (e) {
      toast.error((e as ApiError).message)
    }
  }

  if (running) return <GCRunning id={running} onEnd={end} />
  const previews = plan?.previews ?? []
  const c = plan ? gcText(plan) : null
  return (
    <>
      <button type="button" className="btn h-8 px-3 text-[13px]" onClick={() => void show()}>
        <Trash2 className="size-4" /> Remove all…
      </button>
      <AlertDialog open={open} onOpenChange={setOpen}>
        <AlertDialogContent className="sm:max-w-[560px]">
          <AlertDialogHeader>
            <AlertDialogTitle>{c?.title ?? "Remove previews whose folder or branch is gone?"}</AlertDialogTitle>
            <AlertDialogDescription>
              {err ? `Couldn't list them: ${err}` : plan && previews.length === 0 ? "Nothing is left to clean up." : (c?.body ?? "Listing what goes…")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {previews.length > 0 && (
            <ul className="m-0 flex max-h-[300px] list-none flex-col gap-2.5 overflow-auto p-0 text-[13px]">
              {previews.map((d) => (
                <li key={d.id} className="flex flex-col gap-0.5">
                  <span>
                    <span className="font-medium">{d.id}</span>
                    {d.reason && <span className="text-muted-foreground"> · {d.reason}</span>}
                    {d.running && <span className="text-amber-700 dark:text-amber-300"> · running: it is stopped first</span>}
                  </span>
                  <span className="text-muted-foreground">{deletionLine(d)}</span>
                  {(d.items ?? [])
                    .filter((it) => it.kind === "volume")
                    .map((it) => (
                      <span key={it.name} className="truncate pl-3 font-mono text-xs text-muted-foreground" title={it.name}>
                        {it.name}
                      </span>
                    ))}
                </li>
              ))}
            </ul>
          )}
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={previews.length === 0} onClick={() => void run()}>
              {c?.button ?? "Remove"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

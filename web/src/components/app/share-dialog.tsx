// Switch a preview's service to another preview's shared one, or back to
// its own (T-23). The confirm says what comes up again and restarts, and
// shows the command it runs. The switch is an `up`, which can take a
// while: it runs on the activity log and the row follows it.

import { Loader2 } from "lucide-react"
import { useEffect, useState } from "react"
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
import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, apiSend, previewPath } from "@/lib/api"
import type { SharedService } from "@/lib/api-types"
import { queryClient, useApi } from "@/lib/query"
import { shareChoices, shareText, unshareText, type ConfirmText } from "@/lib/share-actions"
import { useLongAction } from "@/lib/use-long"
import { cn } from "@/lib/utils"

/** Starts the switch; resolves to its activity, or null when refused. */
async function start(id: string, service: string, action: "share" | "unshare", body?: unknown): Promise<string | null> {
  try {
    const r = await apiSend<{ activity?: string }>("POST", `${previewPath(id)}/services/${encodeURIComponent(service)}/${action}?wait=0`, body)
    return r.activity ?? null
  } catch (e) {
    toast.error((e as ApiError).message)
    return null
  }
}

/** Follows a switch until it ends, then says how it went. */
export function ShareRunning({ activity, onEnd }: { activity: string; onEnd: () => void }) {
  const a = useLongAction(activity)
  useEffect(() => {
    const d = a.data
    if (!d || d.outcome === "running") return
    if (d.outcome === "ok") toast.success((d.message ?? "").split("\n")[0] || "Done")
    else toast.error(`${d.title ?? d.kind}: ${d.error ?? "failed"}`)
    for (const k of ["/api/previews", "/api/shared"]) void queryClient.invalidateQueries({ queryKey: [k] })
    void queryClient.invalidateQueries({ predicate: (q) => String(q.queryKey[0]).startsWith("/api/previews/") })
    onEnd()
  }, [a.data, onEnd])
  return (
    <span className="inline-flex h-[34px] max-w-[240px] items-center gap-1.5 px-2 text-xs text-muted-foreground" aria-live="polite">
      <Loader2 className="size-3.5 shrink-0 animate-spin" />
      <span className="truncate">{a.data?.progress || a.data?.title || "Working"}…</span>
    </span>
  )
}

function Confirm({ c }: { c: ConfirmText }) {
  return (
    <>
      <p className="m-0 text-sm text-muted-foreground">{c.body}</p>
      <p className="m-0 text-xs text-muted-foreground">
        It runs <code className="font-mono text-[12px] text-foreground">{c.command}</code> in its folder.
      </p>
    </>
  )
}

/** Pick a shared service to use in place of id's service, then confirm. */
export function ShareDialog({
  id,
  service,
  current,
  open,
  onOpenChange,
  onStarted,
}: {
  id: string
  service: string
  current?: { provider: string; service: string } // the one it uses now, if any
  open: boolean
  onOpenChange: (open: boolean) => void
  onStarted: (activity: string) => void
}) {
  const shared = useApi<SharedService[]>("/api/shared", { enabled: open })
  const choices = shareChoices(shared.data, id, service, current && `${current.provider}.${current.service}`)
  const [picked, setPicked] = useState(0)
  const choice = choices[Math.min(picked, choices.length - 1)]
  const c = choice ? shareText(id, service, choice, current?.provider) : null
  const [pending, setPending] = useState(false)
  const go = async () => {
    if (!choice || pending) return
    setPending(true)
    try {
      const a = await start(id, service, "share", { provider: choice.provider, service: choice.service })
      onOpenChange(false)
      if (a) onStarted(a)
    } finally {
      setPending(false)
    }
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogTitle>{c ? c.title : `Use a shared ${service} in ${id}`}</DialogTitle>
        <DialogDescription>Another preview's shareable service, in place of {current ? `${current.provider}'s` : "its own"}.</DialogDescription>
        {shared.isPending ? (
          <Skeleton className="h-20 rounded-lg" />
        ) : choices.length === 0 ? (
          <p className="m-0 text-sm text-muted-foreground">
            No other preview offers a shareable service that's up and awake. A service is shareable with <code className="font-mono">shareable: true</code> in
            its preview's manifest.
          </p>
        ) : (
          <div role="radiogroup" aria-label="Shared services" className="flex max-h-56 flex-col gap-1 overflow-auto">
            {choices.map((s, i) => (
              <button
                key={`${s.provider}.${s.service}`}
                type="button"
                role="radio"
                aria-checked={s === choice}
                onClick={() => setPicked(i)}
                className={cn(
                  "flex items-center gap-3 rounded-lg border px-3 py-2 text-left text-sm focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none",
                  s === choice ? "border-ring bg-accent" : "border-transparent hover:bg-foreground/5",
                )}
              >
                <span className="min-w-0 flex-1 truncate">
                  <span className="font-medium">{s.service}</span> <span className="text-muted-foreground">on {s.provider}</span>
                </span>
                <span className="shrink-0 text-xs text-muted-foreground">{s.state}</span>
              </button>
            ))}
          </div>
        )}
        {c && <Confirm c={c} />}
        <div className="flex justify-end gap-2">
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={!c || pending} onClick={() => void go()}>
            {c ? c.button : "Use it"}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** Confirm running id's own service again. */
export function UnshareDialog({
  id,
  service,
  provider,
  open,
  onOpenChange,
  onStarted,
}: {
  id: string
  service: string
  provider: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onStarted: (activity: string) => void
}) {
  const c = unshareText(id, service, provider)
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{c.title}</AlertDialogTitle>
          <AlertDialogDescription asChild>
            <div className="flex flex-col gap-2">
              <Confirm c={c} />
            </div>
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            onClick={() => {
              void start(id, service, "unshare").then((a) => a && onStarted(a))
            }}
          >
            {c.button}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

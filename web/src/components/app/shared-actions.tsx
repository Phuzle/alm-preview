// Actions on a shared service (restart, sleep, wake): a confirm that names
// the previews affected, then a long action followed until it ends. Used by
// the Shared list and a shared service's page.

import { Loader2, Moon, RotateCw, Sun } from "lucide-react"
import { useCallback, useEffect, type ReactNode } from "react"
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
import type { SharedService } from "@/lib/api-types"
import { queryClient } from "@/lib/query"
import { actions, activeUsers, confirmText, type SharedAction } from "@/lib/shared"
import { useLongAction } from "@/lib/use-long"
import { sharedKey, type useSharedActions } from "@/lib/use-shared-actions"
import { IconButton } from "./parts"

const actionIcon: Record<SharedAction, ReactNode> = { sleep: <Moon />, wake: <Sun />, restart: <RotateCw /> }
const actionLabel: Record<SharedAction, string> = { sleep: "Sleep", wake: "Wake", restart: "Restart" }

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
    <span className="inline-flex h-[34px] items-center gap-1.5 px-2 text-xs text-muted-foreground" aria-live="polite">
      <Loader2 className="size-3.5 animate-spin" /> {a.data?.title ?? "Working"}…
    </span>
  )
}

type Actions = ReturnType<typeof useSharedActions>

/** The icon buttons for a service's actions, or its running action. */
export function SharedButtons({ s, acts, only }: { s: SharedService; acts: Actions; only?: SharedAction[] }) {
  const running = acts.busy[sharedKey(s)]
  const onEnd = useCallback(() => acts.end(s), [acts, s])
  if (running) return <Running id={running} onEnd={onEnd} />
  return (
    <>
      {actions(s)
        .filter((x) => !only || only.includes(x.action))
        .map(({ action, disabled }) => (
          <IconButton
            key={action}
            label={`${actionLabel[action]} ${action === "restart" ? s.service : s.provider}`}
            disabledWhy={disabled || undefined}
            onClick={() => acts.setAsk({ s, a: action })}
          >
            {actionIcon[action]}
          </IconButton>
        ))}
    </>
  )
}

/** The confirm dialog for the action asked. */
export function SharedConfirm({ acts }: { acts: Actions }) {
  const { ask, setAsk, run } = acts
  const c = ask ? confirmText(ask.s, ask.a) : null
  return (
    <AlertDialog open={!!ask} onOpenChange={(o) => !o && setAsk(null)}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{c?.title}</AlertDialogTitle>
          <AlertDialogDescription>{c?.body}</AlertDialogDescription>
        </AlertDialogHeader>
        {ask && activeUsers(ask.s).length > 0 && ask.a !== "wake" && (ask.s.breaks ?? []).length > 0 && (
          <ul className="flex list-disc flex-col gap-1 pl-4 text-[13px]">
            {[...new Set(ask.s.breaks ?? [])].map((b) => (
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
  )
}

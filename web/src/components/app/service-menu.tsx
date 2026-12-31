// One service's row menu on a preview's Services tab (T-19): Logs, then
// start / stop / restart, and for a stopped container Remove, with a
// confirm that names it. A service another preview provides offers that
// preview's page instead. T-23: any service can switch to another
// preview's shared one, and a shared one back to its own.

import { ExternalLink, Link2, Loader2, MoreHorizontal, Play, RotateCcw, ScrollText, Square, Trash2, Unlink } from "lucide-react"
import { useCallback, useState, type ReactNode } from "react"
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
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { ApiError, apiSend, previewPath } from "@/lib/api"
import type { ServiceStatus, Status } from "@/lib/api-types"
import { queryClient } from "@/lib/query"
import { removeText, serviceMenu, verbOf, type ServiceAction } from "@/lib/service-actions"
import { sharedServicePath } from "@/lib/shared"
import { Link } from "./router"
import { ShareDialog, ShareRunning, UnshareDialog } from "./share-dialog"

const icon: Record<ServiceAction, ReactNode> = { start: <Play />, stop: <Square />, restart: <RotateCcw />, remove: <Trash2 /> }

export function ServiceMenu({ st, s, logs }: { st: Pick<Status, "id" | "state" | "shares" | "network_only">; s: ServiceStatus; logs: string }) {
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState(false)
  const [sharing, setSharing] = useState(false)
  const [unsharing, setUnsharing] = useState(false)
  const [switching, setSwitching] = useState<string | null>(null) // a share or unshare's activity
  const endSwitch = useCallback(() => setSwitching(null), [])
  const items = serviceMenu(st, s)
  const why = items.find((i) => i.kind === "action" && i.disabledWhy)
  const confirm = removeText(st.id, s)

  const run = async (action: ServiceAction) => {
    setBusy(true)
    const t = toast.loading(`${verbOf[action]} ${s.name}…`)
    try {
      const r = await apiSend<{ message?: string }>("POST", `${previewPath(st.id)}/services/${encodeURIComponent(s.name)}/${action}`)
      toast.success(r.message || `${s.name}: done`, { id: t })
    } catch (e) {
      toast.error((e as ApiError).message, { id: t })
    } finally {
      setBusy(false)
      queryClient.invalidateQueries({ queryKey: [previewPath(st.id)] })
      queryClient.invalidateQueries({ queryKey: ["/api/previews"] })
    }
  }

  if (switching) return <ShareRunning activity={switching} onEnd={endSwitch} />
  const share = items.find((i) => i.kind === "share")
  const unshare = items.find((i) => i.kind === "unshare")
  if (busy)
    return (
      <span className="inline-flex size-[34px] items-center justify-center text-muted-foreground" aria-live="polite" aria-label={`Working on ${s.name}`}>
        <Loader2 className="size-4 animate-spin" />
      </span>
    )

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={`More for ${s.name}`}
            className="inline-flex size-[34px] items-center justify-center rounded-[9px] text-muted-foreground hover:bg-foreground/7 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none [&_svg]:size-4"
          >
            <MoreHorizontal />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem asChild>
            <Link to={logs}>
              <ScrollText /> Logs
            </Link>
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          {why?.kind === "action" && <DropdownMenuLabel>{why.disabledWhy}</DropdownMenuLabel>}
          {items.map((i) =>
            i.kind === "provider" ? (
              <DropdownMenuItem key="provider" asChild>
                <Link to={sharedServicePath(i.provider, i.service)}>
                  <ExternalLink /> From {i.provider}: open it there
                </Link>
              </DropdownMenuItem>
            ) : i.kind === "share" ? (
              <DropdownMenuItem key="share" onSelect={() => setSharing(true)}>
                <Link2 /> {i.label}
              </DropdownMenuItem>
            ) : i.kind === "unshare" ? (
              <DropdownMenuItem key="unshare" onSelect={() => setUnsharing(true)}>
                <Unlink /> {i.label}
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem
                key={i.action}
                disabled={!!i.disabledWhy}
                onSelect={() => (i.action === "remove" ? setAsking(true) : void run(i.action))}
                className={i.action === "remove" ? "text-red-700 focus:text-red-700 dark:text-red-300 dark:focus:text-red-300" : undefined}
              >
                {icon[i.action]} {i.label}
              </DropdownMenuItem>
            ),
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {share?.kind === "share" && (
        <ShareDialog id={st.id} service={s.name} current={share.current} open={sharing} onOpenChange={setSharing} onStarted={setSwitching} />
      )}
      {unshare?.kind === "unshare" && (
        <UnshareDialog id={st.id} service={s.name} provider={unshare.provider} open={unsharing} onOpenChange={setUnsharing} onStarted={setSwitching} />
      )}
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{confirm.title}</AlertDialogTitle>
            <AlertDialogDescription>{confirm.body}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={() => void run("remove")}>
              {confirm.button}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

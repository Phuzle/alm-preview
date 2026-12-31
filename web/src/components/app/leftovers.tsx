// Remove a preview's leftover containers (T-20), from the preview page's
// line under the facts and from Doctor's "Leftover containers" rows. The
// confirm lists each container; then one POST .../leftovers, which checks
// again that each is still a leftover.

import { Loader2, Trash2 } from "lucide-react"
import { useState } from "react"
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
import { ApiError, apiSend, previewPath } from "@/lib/api"
import { leftoverText, type LeftoverItem } from "@/lib/leftovers"
import { queryClient } from "@/lib/query"

export function RemoveLeftovers({ id, items, look = "link", label }: { id: string; items: LeftoverItem[]; look?: "link" | "small"; label?: string }) {
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const c = leftoverText(id, items)

  const run = async () => {
    setBusy(true)
    const t = toast.loading(`Removing leftover containers of ${id}…`)
    try {
      const r = await apiSend<{ message?: string }>("POST", `${previewPath(id)}/leftovers`, { containers: items.map((l) => l.container) })
      toast.success(r.message || "Removed", { id: t })
    } catch (e) {
      toast.error((e as ApiError).message, { id: t })
    } finally {
      setBusy(false)
      for (const k of [previewPath(id), "/api/doctor", "/api/previews"]) void queryClient.invalidateQueries({ queryKey: [k] })
    }
  }

  if (items.length === 0) return null
  if (busy)
    return (
      <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground" aria-live="polite">
        <Loader2 className="size-3.5 animate-spin" /> Removing…
      </span>
    )
  return (
    <>
      {look === "link" ? (
        <button type="button" className="link text-xs" onClick={() => setAsking(true)}>
          Remove…
        </button>
      ) : (
        <button type="button" className="btn h-8 px-3 text-[13px]" onClick={() => setAsking(true)}>
          <Trash2 className="size-4" /> {label ?? "Remove…"}
        </button>
      )}
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle className="break-all">{c.title}</AlertDialogTitle>
            <AlertDialogDescription>{c.body}</AlertDialogDescription>
          </AlertDialogHeader>
          {items.length > 1 && (
            <ul className="m-0 flex max-h-48 list-none flex-col gap-1 overflow-auto p-0 text-[13px]">
              {items.map((l) => (
                <li key={l.container} className="flex gap-3">
                  <span className="min-w-0 truncate font-mono">{l.container}</span>
                  {l.why && <span className="ml-auto shrink-0 text-muted-foreground">{l.why}</span>}
                </li>
              ))}
            </ul>
          )}
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={() => void run()}>
              {c.button}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

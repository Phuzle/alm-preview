// Delete volumes from the Data page, a store's page and Doctor's "Data
// nobody owns" (T-21). A confirm names each volume and its size and says
// it can't be undone; then DELETE /api/data/{id} for each, one at a time.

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
import { ApiError, apiSend } from "@/lib/api"
import { queryClient } from "@/lib/query"
import { deleteText, sizeText, type Store } from "@/lib/stores"
import { IconButton } from "./parts"

export function DeleteData({
  stores,
  blocked,
  look = "icon",
  onDeleted,
  text,
}: {
  stores: Store[]
  blocked?: string | null // why not, when it can't
  look?: "icon" | "button" | "small"
  onDeleted?: () => void
  /** The button's words, instead of "Delete…". */
  text?: string
}) {
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const c = deleteText(stores)
  const label = stores.length === 1 ? `Delete ${stores[0].name}` : `Delete ${stores.length} volumes`

  const run = async () => {
    setBusy(true)
    let failed = 0
    for (const s of stores) {
      try {
        const r = await apiSend<{ message?: string }>("DELETE", `/api/data/${encodeURIComponent(s.id)}`)
        toast.success(r.message || `Deleted ${s.name}`)
      } catch (e) {
        failed++
        toast.error(`${s.name}: ${(e as ApiError).message}`)
      }
    }
    setBusy(false)
    for (const k of ["/api/data", "/api/doctor", "/api/previews"]) void queryClient.invalidateQueries({ queryKey: [k] })
    if (failed < stores.length) onDeleted?.()
  }

  if (busy)
    return (
      <span className="inline-flex h-[34px] items-center gap-1.5 px-2 text-xs text-muted-foreground" aria-live="polite">
        <Loader2 className="size-3.5 animate-spin" /> Deleting…
      </span>
    )

  return (
    <>
      {look === "icon" ? (
        <IconButton label={label} disabledWhy={blocked ?? undefined} onClick={() => setAsking(true)}>
          <Trash2 />
        </IconButton>
      ) : (
        <button
          type="button"
          className={look === "small" ? "btn h-8 px-3 text-[13px]" : "btn"}
          disabled={!!blocked}
          title={blocked ?? undefined}
          onClick={() => setAsking(true)}
        >
          <Trash2 className="size-4" /> {text ?? (stores.length === 1 ? "Delete…" : `Delete ${stores.length}…`)}
        </button>
      )}
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle className="break-all">{c.title}</AlertDialogTitle>
            <AlertDialogDescription>{c.body}</AlertDialogDescription>
          </AlertDialogHeader>
          {stores.length > 1 && (
            <ul className="m-0 flex max-h-48 list-none flex-col gap-1 overflow-auto p-0 text-[13px]">
              {stores.map((s) => (
                <li key={s.id} className="flex gap-3">
                  <span className="min-w-0 truncate font-mono">{s.name}</span>
                  <span className="ml-auto shrink-0 font-mono text-muted-foreground">{sizeText(s.size)}</span>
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

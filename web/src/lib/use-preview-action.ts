import { useState } from "react"
import { toast } from "sonner"
import { ApiError, apiSend, previewPath } from "./api"
import { queryClient } from "./query"

/** Runs a preview action (wake, restart, sleep, stop) with a toast. */
export function usePreviewAction() {
  const [busy, setBusy] = useState("") // "ID action" while one runs
  const run = async (id: string, action: string, verb: string) => {
    setBusy(`${id} ${action}`)
    const t = toast.loading(`${verb} ${id}…`)
    try {
      const r = await apiSend<{ message?: string }>("POST", `${previewPath(id)}/${action}`)
      toast.success(r.message || `${verb} ${id}: done`, { id: t })
    } catch (e) {
      toast.error((e as ApiError).message, { id: t })
    } finally {
      setBusy("")
      queryClient.invalidateQueries({ queryKey: [previewPath(id)] })
      queryClient.invalidateQueries({ queryKey: ["/api/previews"] })
    }
  }
  return { busy, run }
}

// State for actions on shared services: which confirm is open, and which
// long actions are running, by service.

import { useCallback, useState } from "react"
import { toast } from "sonner"
import { ApiError, apiSend } from "./api"
import type { LongStarted, SharedService } from "./api-types"
import type { SharedAction } from "./shared"

export const sharedKey = (s: SharedService) => `${s.provider} ${s.service}`
const sharedPath = (s: SharedService, a: SharedAction) =>
  `/api/shared/${s.provider.split("/").map(encodeURIComponent).join("/")}/${encodeURIComponent(s.service)}/${a}`

export function useSharedActions() {
  const [ask, setAsk] = useState<{ s: SharedService; a: SharedAction } | null>(null)
  const [busy, setBusy] = useState<Record<string, string>>({})
  const run = async (s: SharedService, a: SharedAction) => {
    try {
      const r = await apiSend<LongStarted>("POST", sharedPath(s, a))
      setBusy((b) => ({ ...b, [sharedKey(s)]: r.action }))
    } catch (e) {
      toast.error((e as ApiError).message)
    }
  }
  const end = useCallback(
    (s: SharedService) =>
      setBusy((b) => {
        const n = { ...b }
        delete n[sharedKey(s)]
        return n
      }),
    [],
  )
  return { ask, setAsk, busy, run, end }
}

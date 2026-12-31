// Running failed hook runs again (T-28): one long action per run, one
// after another. Which runs can is rerunWhy in hook-runs.ts.

import { apiGet, apiSend, previewPath } from "./api"
import type { Activity } from "./api-types"
import { recheck } from "./recheck"
import { queryClient } from "./query"

/** The end of a long action, polled once a second. */
async function settle(id: string, onProgress?: (p: string) => void): Promise<Activity> {
  for (;;) {
    const a = await apiGet<Activity>(`/api/activity/${encodeURIComponent(id)}`)
    if (a.outcome !== "running") return a
    if (a.progress) onProgress?.(a.progress)
    await new Promise((r) => setTimeout(r, 1000))
  }
}

/** Runs each of owner's hook runs again, in turn. It stops at the first
 * that is refused or fails again, and says which. */
export async function rerunAll(owner: string, runs: string[], onProgress?: (p: string) => void): Promise<{ ok: boolean; message: string }> {
  let last = ""
  try {
    for (const run of runs) {
      const { action } = await apiSend<{ action: string }>("POST", `${previewPath(owner)}/hook-runs/${encodeURIComponent(run)}/rerun`, {})
      const a = await settle(action, onProgress)
      if (a.outcome !== "ok") return { ok: false, message: a.error ?? "It failed again" }
      last = a.message ?? ""
    }
    return { ok: true, message: runs.length > 1 ? `${runs.length} hook runs ran again and worked` : last }
  } catch (e) {
    return { ok: false, message: (e as Error).message }
  } finally {
    for (const k of [`${previewPath(owner)}`, "/api/shared"]) void queryClient.invalidateQueries({ queryKey: [k] })
    void recheck()
  }
}

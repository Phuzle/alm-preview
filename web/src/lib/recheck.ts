import { apiGet } from "./api"
import type { DoctorReport } from "./api-types"
import { queryClient } from "./query"

/** After a fix: Doctor checks again now, and the lists refresh. */
export async function recheck() {
  for (const k of ["/api/previews", "/api/data"]) void queryClient.invalidateQueries({ queryKey: [k] })
  try {
    queryClient.setQueryData(["/api/doctor"], await apiGet<DoctorReport>("/api/doctor?fresh=1"))
  } catch {
    void queryClient.invalidateQueries({ queryKey: ["/api/doctor"] })
  }
}

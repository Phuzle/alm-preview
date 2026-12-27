import { useQuery } from "@tanstack/react-query"
import { apiGet } from "./api"
import type { Activity } from "./api-types"

/**
 * Follows a long action the service runs (remove, shared services) through
 * its activity log entry, once a second until it ends.
 */
export function useLongAction(id: string | null) {
  return useQuery<Activity>({
    queryKey: ["/api/activity/" + id],
    queryFn: ({ signal }) => apiGet<Activity>(`/api/activity/${encodeURIComponent(id!)}`, signal),
    enabled: id !== null,
    refetchInterval: (q) => (q.state.data && q.state.data.outcome !== "running" ? false : 1000),
    staleTime: 0,
  })
}

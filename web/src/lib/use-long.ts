import { useQuery } from "@tanstack/react-query"
import { apiGet } from "./api"
import type { LongAction } from "./api-types"

/**
 * Follows a long action the service runs (remove, shared services), once a
 * second until it ends. Until W1d's activity log is merged this reads
 * GET /api/long/{id}; then it reads the log's entry instead.
 */
export function useLongAction(id: string | null) {
  return useQuery<LongAction>({
    queryKey: ["/api/long/" + id],
    queryFn: ({ signal }) => apiGet<LongAction>(`/api/long/${encodeURIComponent(id!)}`, signal),
    enabled: id !== null,
    refetchInterval: (q) => (q.state.data && q.state.data.state !== "running" ? false : 1000),
    staleTime: 0,
  })
}

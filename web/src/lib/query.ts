import { QueryCache, QueryClient, useQuery } from "@tanstack/react-query"
import { ApiError, apiGet } from "./api"

/** Set by App: called when any answer says we're signed out. */
export const signedOut = { handler: () => {} }

export const queryClient = new QueryClient({
  queryCache: new QueryCache({
    onError: (e) => {
      if (e instanceof ApiError && e.status === 401) signedOut.handler()
    },
  }),
  defaultOptions: {
    queries: {
      // The event stream says when something is stale; no polling.
      staleTime: 60_000,
      retry: (n, e) => !(e instanceof ApiError && (e.status === 401 || e.status === 404)) && n < 2,
      refetchOnWindowFocus: false,
    },
  },
})

/** Reads an API path; the path is the query's key. */
export function useApi<T>(path: string | null, opts?: { enabled?: boolean; refetchEvery?: (data: T | undefined) => number | false }) {
  const every = opts?.refetchEvery
  return useQuery<T, ApiError>({
    queryKey: [path],
    queryFn: ({ signal }) => apiGet<T>(path!, signal),
    enabled: path !== null && opts?.enabled !== false,
    refetchInterval: every ? (q) => every(q.state.data) : undefined,
  })
}

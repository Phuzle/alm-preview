import { createContext, useContext } from "react"

export interface RouterValue {
  pathname: string
  search: URLSearchParams
  navigate: (to: string, opts?: { replace?: boolean }) => void
  /** Changes some query parameters of this page (empty or null removes one). */
  setParams: (p: Record<string, string | null>, opts?: { replace?: boolean }) => void
}

export const RouterContext = createContext<RouterValue | null>(null)

export function useRouter(): RouterValue {
  const r = useContext(RouterContext)
  if (!r) throw new Error("useRouter outside RouterProvider")
  return r
}

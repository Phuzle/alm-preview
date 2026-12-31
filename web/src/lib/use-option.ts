// Round 3 mockups (T-14, T-15): option A (the default) or B, kept in the
// address as ?option=b.

import { useRouter } from "./router-context"

export type Option = "a" | "b"

export function useOption(): Option {
  const { search } = useRouter()
  return search.get("option") === "b" ? "b" : "a"
}

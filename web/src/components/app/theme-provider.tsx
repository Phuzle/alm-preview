import { useCallback, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from "react"
import { apiSend } from "@/lib/api"
import type { Settings } from "@/lib/api-types"
import { queryClient, useApi } from "@/lib/query"
import { applyTheme, ThemeContext, type Theme } from "@/lib/theme-context"

const isTheme = (t: unknown): t is Theme => t === "light" || t === "dark" || t === "system"

const mq = () => window.matchMedia("(prefers-color-scheme: dark)")
function subscribe(fn: () => void) {
  const m = mq()
  m.addEventListener("change", fn)
  return () => m.removeEventListener("change", fn)
}

/** The theme lives in the API's settings, so the popup shares it. */
export function ThemeProvider({ children, enabled }: { children: ReactNode; enabled: boolean }) {
  // What /theme.js set before the first paint, until the API answers.
  const [initial] = useState<Theme>(() => (isTheme(document.documentElement.dataset.theme) ? (document.documentElement.dataset.theme as Theme) : "system"))
  const [pending, setPending] = useState<Theme | null>(null)
  const settings = useApi<Settings>("/api/settings", { enabled })
  const fromApi = isTheme(settings.data?.theme) ? settings.data.theme : null
  const theme = pending ?? fromApi ?? initial
  const systemDark = useSyncExternalStore(subscribe, () => mq().matches)
  const resolved = theme === "system" ? (systemDark ? "dark" : "light") : theme
  useEffect(() => applyTheme(theme), [theme, systemDark])
  const setTheme = useCallback((t: Theme) => {
    setPending(t)
    apiSend<Settings>("PUT", "/api/settings", { theme: t })
      .then((s) => queryClient.setQueryData(["/api/settings"], s))
      .catch(() => queryClient.invalidateQueries({ queryKey: ["/api/settings"] }))
      .finally(() => setPending(null))
  }, [])
  const value = useMemo(() => ({ theme, resolved: resolved as "light" | "dark", setTheme }), [theme, resolved, setTheme])
  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

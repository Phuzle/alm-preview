import { createContext, useContext } from "react"

export type Theme = "light" | "dark" | "system"

export interface ThemeValue {
  theme: Theme
  resolved: "light" | "dark"
  setTheme: (t: Theme) => void
}

export const ThemeContext = createContext<ThemeValue>({ theme: "system", resolved: "dark", setTheme: () => {} })

export const useTheme = () => useContext(ThemeContext)

export function resolveTheme(t: Theme): "light" | "dark" {
  if (t === "system") return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light"
  return t
}

/** Does what /theme.js does before the first paint. */
export function applyTheme(t: Theme) {
  const dark = resolveTheme(t) === "dark"
  const e = document.documentElement
  e.classList.toggle("dark", dark)
  e.dataset.theme = t
  e.style.colorScheme = dark ? "dark" : "light"
}

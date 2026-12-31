// The autosleep default as the Settings page offers it. The API takes a Go
// duration ("2h", "30m") or "off".

import type { Autosleep } from "./api-types"

export const sleepChoices: { value: string; label: string }[] = [
  { value: "off", label: "Never" },
  { value: "30m", label: "After 30 min idle" },
  { value: "1h", label: "After 1 h idle" },
  { value: "2h", label: "After 2 h idle" },
  { value: "4h", label: "After 4 h idle" },
  { value: "8h", label: "After 8 h idle" },
  { value: "24h", label: "After a day idle" },
]

/** Parses a Go duration into minutes ("1h30m" → 90); null if it isn't one. */
export function minutes(v: string): number | null {
  if (!/^(\d+(\.\d+)?(h|m|s))+$/.test(v)) return null
  let total = 0
  for (const [, n, unit] of v.matchAll(/(\d+(?:\.\d+)?)(h|m|s)/g)) total += Number(n) * (unit === "h" ? 60 : unit === "m" ? 1 : 1 / 60)
  return total
}

/** Words for a sleep_after value: "Never", "After 2 h idle", "After 1 h 30 min idle". */
export function sleepLabel(v: string): string {
  const known = sleepChoices.find((c) => c.value === v)
  if (known) return known.label
  const m = minutes(v)
  if (m === null) return v
  if (m === 0) return "Never"
  const h = Math.floor(m / 60)
  const rest = Math.round(m % 60)
  const parts = [h ? `${h} h` : "", rest ? `${rest} min` : ""].filter(Boolean)
  return `After ${parts.join(" ")} idle`
}

/** The choices, with v added when it's one of its own (set with the CLI). */
export function choicesWith(v: string): { value: string; label: string }[] {
  if (sleepChoices.some((c) => c.value === v)) return sleepChoices
  return [...sleepChoices, { value: v, label: sleepLabel(v) }]
}

/** A project's autosleep (T-27): its own value if it has one, else the default. */
export function sleepFor(a: Autosleep, project: string): { value: string; own: boolean } {
  const own = a.projects?.[project]
  return own ? { value: own, own: true } : { value: a.default, own: false }
}

/** A project's picker: "Default" (naming what that is) first, then the choices. */
export function projectChoices(a: Autosleep, project: string): { value: string; label: string }[] {
  const own = a.projects?.[project]
  return [{ value: "default", label: `Default: ${sleepLabel(a.default)}` }, ...choicesWith(own ?? "off")]
}

/** The projects with a value of their own, by name. */
export function ownSleep(a: Autosleep): { project: string; label: string }[] {
  return Object.entries(a.projects ?? {})
    .sort(([x], [y]) => x.localeCompare(y))
    .map(([project, v]) => ({ project, label: sleepLabel(v) }))
}

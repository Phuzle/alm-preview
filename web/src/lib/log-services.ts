// The logs tab's service list: which services, in what order, what is
// selected and how keys move through it. Pure logic, tested with `bun test`.

import { pillFor, type Tone } from "./pill"

export interface SvcInfo {
  name: string
  state?: string // undefined: a service only the log stream names
  health?: string
  done?: boolean // a one-shot job the latest up ran to the end (T-20)
  failed?: string // a manifest service that crashed: "exited 1" (T-20)
}

export interface SvcRow {
  name: string
  tone: Tone
  word: string // "" when its state isn't known
  trouble: boolean
  errors: number // error lines since the page opened
}

/** A service's health when it is running and has one, else its state. */
export function svcWord(s: Pick<SvcInfo, "state" | "health" | "done" | "failed">): string {
  if (s.done) return "done"
  if (s.failed) return `failed (${s.failed})` // a manifest service that crashed (T-20)
  if (s.state === "running" && s.health && s.health !== "none") return s.health
  return s.state ?? ""
}

/** The list's rows: trouble first (broken or needing a look), then the
 * rest, each part by name. A stopped service is trouble only while its
 * preview runs (resting: the preview is asleep or stopped). */
export function serviceRows(services: SvcInfo[], errors: Record<string, number>, resting = false): SvcRow[] {
  const rows = services.map((s): SvcRow => {
    const known = s.state !== undefined
    const word = svcWord(s)
    const exited = !resting && (word.startsWith("exited") || word.startsWith("failed") || word === "dead")
    const p = exited ? { tone: "bad" as const, word: "Exited" } : pillFor(word)
    return {
      name: s.name,
      tone: known ? p.tone : "idle",
      word: known ? p.word : "",
      trouble: known && (p.tone === "bad" || p.tone === "warn"),
      errors: errors[s.name] ?? 0,
    }
  })
  return rows.sort((a, b) => Number(b.trouble) - Number(a.trouble) || a.name.localeCompare(b.name))
}

/** Rows whose name contains the filter, ignoring case. */
export function narrow(rows: SvcRow[], q: string): SvcRow[] {
  const f = q.trim().toLowerCase()
  return f ? rows.filter((r) => r.name.toLowerCase().includes(f)) : rows
}

/** The selection after picking a service (null: all of them). With add
 * (Cmd/Ctrl), it is toggled in or out; choosing every service is "all". */
export function choose(sel: string[], name: string | null, add: boolean, total: number): string[] {
  if (name === null) return []
  if (!add) return [name]
  const next = sel.includes(name) ? sel.filter((s) => s !== name) : [...sel, name]
  return next.length >= total ? [] : next
}

/** `[` and `]`: the previous or next service in the list's order, going
 * round through "all" (null). */
export function step(order: string[], sel: string[], dir: 1 | -1): string | null {
  const ring: (string | null)[] = [null, ...order]
  const at = sel.length === 1 ? Math.max(0, ring.indexOf(sel[0])) : 0
  return ring[(at + dir + ring.length) % ring.length]
}

/** Whether log lines need the service name: only when more than one
 * service can show. */
export function showServiceColumn(sel: string[], total: number): boolean {
  return sel.length !== 1 && total > 1
}

// What needs you, one entry per object (a preview, a removed preview's
// data, this Mac's tool), from Doctor's report and the previews list. The
// Overview's cards, its header, the Doctor page's pill, the nav's Doctor
// dot and the popup's badge all count these, so they show one number.
// Pure, tested with `bun test`; the popup builds it too.

import type { Check, DoctorReport, Finding, Row, Snapshot, Touch } from "./api-types"
import { classify } from "./states"

export interface Problem {
  key: string
  /** The object, named once: a preview's id, a removed preview's name, a tool. */
  name: string
  gone: boolean // a removed preview: no page to open
  tone: "bad" | "warn"
  /** One line: what is wrong. */
  what: string
  /** Where it came from: a Doctor finding on it, a broken preview Doctor
   * doesn't name, or a check of this Mac. */
  finding?: Finding
  touch?: Touch
  row?: Row
  check?: Check
  /** Other findings on the same object, left to the Doctor page. */
  more: number
}

const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** The finding in one line, its cause named once and the object not at all. */
export function whatOf(f: Pick<Finding, "cause" | "title">, detail: string): string {
  switch (f.cause) {
    case "hook-failed":
      return `Hook failed: ${detail}`
    case "port-taken":
    case "up-failed":
      return cap(detail)
    case "folder-gone":
      return cap(detail)
    case "orphan-data":
      return `Nobody owns it: ${detail}`
    case "leftovers":
      return /leftover/i.test(detail) ? cap(detail) : `Leftover: ${detail}`
    case "untrusted":
      return "Manifest changed since it was approved"
    default:
      return `${f.title}: ${detail}`
  }
}

/** Whether the dashboard has a button for this finding on this object. */
export function fixable(f: Finding, t: Touch): boolean {
  if (f.cause === "orphan-data") return true
  if (t.gone) return false
  if (f.action === "rerun") return !!t.owner && (t.reruns ?? []).length > 0
  if (f.action === "leftovers") return (t.leftovers ?? []).length > 0
  return ["start", "trust", "gc", "remove"].includes(f.action ?? "")
}

const toneOf = (status: string): "bad" | "warn" => (status === "fail" ? "bad" : "warn")
const rank = { bad: 0, warn: 1 }

/** Everything that needs you, worst first, then by name. */
export function problems(snap: Snapshot | undefined, doctor: DoctorReport | undefined): Problem[] {
  const by = new Map<string, Problem>()
  for (const f of doctor?.findings ?? []) {
    for (const t of f.previews ?? []) {
      const p: Problem = { key: t.id, name: t.id, gone: !!t.gone, tone: toneOf(f.status), what: whatOf(f, t.detail), finding: f, touch: t, more: 0 }
      const had = by.get(t.id)
      if (!had) {
        by.set(t.id, p)
        continue
      }
      // Keep the worse; between equals, the one the dashboard can fix.
      const better = rank[p.tone] < rank[had.tone] || (p.tone === had.tone && fixable(f, t) && !fixable(had.finding!, had.touch!))
      by.set(t.id, { ...(better ? p : had), more: had.more + 1 })
    }
  }
  // Broken previews Doctor doesn't name: a crashed or unhealthy service.
  for (const r of snap?.previews ?? []) {
    if (classify(r.state).kind !== "failing" || by.has(r.id)) continue
    by.set(r.id, { key: r.id, name: r.id, gone: false, tone: "bad", what: cap(r.trouble || r.state), row: r, more: 0 })
  }
  for (const c of doctor?.machine ?? []) {
    if (c.status === "ok") continue
    by.set(`mac:${c.name}`, { key: `mac:${c.name}`, name: c.name, gone: false, tone: toneOf(c.status), what: c.detail, check: c, more: 0 })
  }
  return [...by.values()].sort((a, b) => rank[a.tone] - rank[b.tone] || a.name.localeCompare(b.name))
}

/** How many objects need you: the one number every page shows. */
export const problemCount = (snap: Snapshot | undefined, doctor: DoctorReport | undefined) => problems(snap, doctor).length

/** Whether any of them is broken (red) rather than worth a look (amber). */
export const anyBroken = (ps: Problem[]) => ps.some((p) => p.tone === "bad")

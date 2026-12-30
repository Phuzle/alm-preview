// The Doctor page's model: this Mac's checks (as `pv doctor` makes them)
// and findings across every preview, grouped by cause, each with its fix.
// The shapes are the API's (preview.DoctorReport).

import type { Check, DoctorReport, Finding, Touch } from "./api-types"

export type { Check, DoctorReport, Finding, Touch }

const rank: Record<string, number> = { fail: 0, warn: 1, ok: 2 }
const rankOf = (s: string) => rank[s] ?? 1

/** Failures first, then warnings; within each, the most previews first. */
export function byCause(fs: Finding[] | null | undefined): Finding[] {
  return [...(fs ?? [])].sort(
    (a, b) => rankOf(a.status) - rankOf(b.status) || (b.previews ?? []).length - (a.previews ?? []).length || a.title.localeCompare(b.title),
  )
}

export interface PreviewFindings {
  id: string
  status: string // warn or fail
  gone: boolean
  items: { finding: Finding; touch: Touch }[]
}

/** By preview: the same findings per preview, worst first. */
export function byPreview(fs: Finding[] | null | undefined): PreviewFindings[] {
  const by = new Map<string, PreviewFindings>()
  for (const f of byCause(fs)) {
    for (const t of f.previews ?? []) {
      const p = by.get(t.id) ?? { id: t.id, status: "warn", gone: false, items: [] }
      p.items.push({ finding: f, touch: t })
      if (f.status === "fail") p.status = "fail"
      if (t.gone) p.gone = true
      by.set(t.id, p)
    }
  }
  return [...by.values()].sort((a, b) => rankOf(a.status) - rankOf(b.status) || b.items.length - a.items.length || a.id.localeCompare(b.id))
}

/** How many things need a look: findings plus machine checks that aren't ok. */
export function troubleCount(r: DoctorReport | undefined): number {
  if (!r) return 0
  return (r.findings ?? []).length + (r.machine ?? []).filter((c) => c.status !== "ok").length
}

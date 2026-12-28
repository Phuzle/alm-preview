import type { Row } from "./api-types"
import { classify, matchesFilter, type Filter, type StateLook } from "./states"

export interface Card {
  row: Row
  slug: string
  look: StateLook
}

export interface Group {
  project: string
  dir: string // the project's folder: the common parent of its previews
  cards: Card[]
  failing: number
}

/** Previews grouped by project: trouble first, then by name (projects and
 * previews). When
 * the list couldn't be read (unknown), every state is "not known". */
export function groupPreviews(rows: Row[], opts: { filter: Filter; q: string; unknown: boolean }): Group[] {
  const q = opts.q.trim().toLowerCase()
  const by = new Map<string, Group>()
  for (const row of rows) {
    const look = opts.unknown ? classify("") : classify(row.state)
    if (!matchesFilter(look.kind, opts.filter)) continue
    const slug = row.id.slice(row.project.length + 1) || row.id
    if (q) {
      const hay = [row.id, row.branch ?? "", row.commit ?? "", row.dir, ...Object.keys(row.urls ?? {}), ...Object.values(row.urls ?? {})]
        .join(" ")
        .toLowerCase()
      if (!hay.includes(q)) continue
    }
    let g = by.get(row.project)
    if (!g) {
      g = { project: row.project, dir: parentDir(row.dir), cards: [], failing: 0 }
      by.set(row.project, g)
    }
    g.cards.push({ row, slug, look })
    if (look.kind === "failing") g.failing++
  }
  const groups = [...by.values()]
  for (const g of groups) {
    g.cards.sort((a, b) => Number(b.look.kind === "failing") - Number(a.look.kind === "failing") || a.slug.localeCompare(b.slug))
  }
  groups.sort((a, b) => Number(b.failing > 0) - Number(a.failing > 0) || a.project.localeCompare(b.project))
  return groups
}

function parentDir(d: string): string {
  const i = d.replace(/\/+$/, "").lastIndexOf("/")
  return i > 0 ? d.slice(0, i) : d
}

/** Shortens /Users/NAME/... to ~/... for display. */
export function tildify(p: string): string {
  return p.replace(/^\/(Users|home)\/[^/]+/, "~")
}

const units: Record<string, number> = { B: 1, KiB: 1024, KB: 1000, MiB: 1024 ** 2, MB: 1000 ** 2, GiB: 1024 ** 3, GB: 1000 ** 3, TiB: 1024 ** 4 }

/** Bytes in docker's memory figure ("398MiB", "1.5 GiB"), or null. */
export function memBytes(s: string | undefined): number | null {
  const m = /^([\d.]+)\s*([KMGT]i?B|B)$/.exec((s ?? "").trim())
  if (!m) return null
  const n = Number(m[1]) * (units[m[2]] ?? NaN)
  return Number.isFinite(n) ? n : null
}

/** A byte count as "22 MiB", "1.5 GiB". */
export function formatBytes(n: number): string {
  if (n < 1024 ** 2) return `${Math.round(n / 1024)} KiB`
  if (n < 1024 ** 3) return `${Math.round(n / 1024 ** 2)} MiB`
  return `${(n / 1024 ** 3).toFixed(1).replace(/\.0$/, "")} GiB`
}

/** The rows' memory added up, or "" while none is known. */
export function totalMemory(rows: Row[]): string {
  let sum = 0
  let any = false
  for (const r of rows) {
    const b = memBytes(r.memory)
    if (b !== null) {
      sum += b
      any = true
    }
  }
  return any ? formatBytes(sum) : ""
}

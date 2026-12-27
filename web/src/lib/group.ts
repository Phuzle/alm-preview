import type { Row } from "./api-types"
import { classify, kindOrder, matchesFilter, type Filter, type StateLook } from "./states"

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

/** Previews grouped by project, failing first (projects and cards). When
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
    g.cards.sort((a, b) => kindOrder[a.look.kind] - kindOrder[b.look.kind] || Number(b.row.current) - Number(a.row.current) || a.slug.localeCompare(b.slug))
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

// The Overview page's model (T-14): one line per project with its
// previews' states and memory, providers of shared services, and the last
// few actions. What needs you is problems.ts. Pure, tested with `bun test`.

import type { Activity, Row, SharedService } from "./api-types"
import { classify, kindOrder, type Kind } from "./states"

/** Docker's memory words ("398MiB", "1.2GiB") in bytes; 0 when unknown. */
export function memBytes(m?: string): number {
  if (!m) return 0
  const r = /^([\d.]+)\s*([KMG])i?B$/i.exec(m.trim())
  if (!r) return 0
  const unit = r[2].toUpperCase()
  return Number(r[1]) * (unit === "G" ? 1024 ** 3 : unit === "M" ? 1024 ** 2 : 1024)
}

/** "2.1 GB", "412 MB". */
export function memText(bytes: number): string {
  if (bytes >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(1)} GB`
  return `${Math.round(bytes / 1024 ** 2)} MB`
}

export interface ProjectLine {
  project: string
  previews: Row[] // trouble first, then by name
  memory: number
  worst: Kind
  /** Shared services its previews provide. */
  provides: number
}

/** One line per project, the projects with trouble first. */
export function projects(rows: Row[] | null | undefined, shared?: SharedService[] | null): ProjectLine[] {
  const by = new Map<string, ProjectLine>()
  for (const r of rows ?? []) {
    const p = by.get(r.project) ?? { project: r.project, previews: [], memory: 0, worst: "unknown" as Kind, provides: 0 }
    p.previews.push(r)
    p.memory += memBytes(r.memory)
    const k = classify(r.state).kind
    if (kindOrder[k] < kindOrder[p.worst]) p.worst = k
    by.set(r.project, p)
  }
  for (const s of shared ?? []) {
    const p = by.get(s.provider.split("/")[0])
    if (p) p.provides++
  }
  for (const p of by.values()) p.previews.sort((a, b) => kindOrder[classify(a.state).kind] - kindOrder[classify(b.state).kind] || a.id.localeCompare(b.id))
  return [...by.values()].sort((a, b) => kindOrder[a.worst] - kindOrder[b.worst] || a.project.localeCompare(b.project))
}

/** Memory of every preview that reports it. */
export const totalMemory = (rows: Row[] | null | undefined) => (rows ?? []).reduce((n, r) => n + memBytes(r.memory), 0)

/** The last few actions, newest first. */
export function recent(entries: Activity[] | null | undefined, n = 7): Activity[] {
  return [...(entries ?? [])].sort((a, b) => b.started.localeCompare(a.started)).slice(0, n)
}

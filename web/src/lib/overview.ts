// The Overview page's model (T-14 mockup): one list of what needs you,
// built from the previews list and Doctor's report, one row per object so
// a name shows once; then counts of what runs and how much memory it takes.

import type { Activity, DoctorReport, Row, SharedService, Snapshot } from "./api-types"
import { pagePath } from "./api"
import { classify, type Kind } from "./states"

/** What a trouble row's button does. Each says what it will do first. */
export type Fix =
  | { kind: "start"; id: string; label: string }
  | { kind: "restart"; id: string; label: string }
  | { kind: "link"; to: string; label: string } // opens the page that does it (remove page, diff)
  | { kind: "pretend"; label: string; does: string } // an API that round 3 adds (T-20..T-22, T-28)

export interface Trouble {
  key: string
  /** The object: a preview, a volume's owner, this Mac. */
  name: string
  to?: string // its page; none for a removed preview
  tone: "bad" | "warn"
  word: string // the pill: Broken, Look
  what: string // one line: what is wrong
  fix?: Fix
  more: number // other findings on the same object (shown as "+N on Doctor")
}

const rank = { bad: 0, warn: 1 }

/** "398MiB" → bytes. */
export function memBytes(m?: string): number {
  if (!m) return 0
  const r = /^([\d.]+)\s*([KMG]i?B)$/i.exec(m.trim())
  if (!r) return 0
  const n = Number(r[1])
  const unit = r[2].toUpperCase()[0]
  return n * (unit === "G" ? 1024 ** 3 : unit === "M" ? 1024 ** 2 : 1024)
}

export function memText(bytes: number): string {
  if (bytes >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(1)} GB`
  return `${Math.round(bytes / 1024 ** 2)} MB`
}

function fixFor(cause: string, id: string, gone: boolean, detail: string): Fix | undefined {
  switch (cause) {
    case "port-taken":
      return { kind: "start", id, label: "Start again" }
    case "folder-gone":
      return { kind: "link", to: `${pagePath(id)}/remove`, label: "Remove…" }
    case "orphan-data": {
      const size = /([\d.]+ [KMGT]?B)/.exec(detail)?.[1]
      return { kind: "pretend", label: size ? `Delete ${size}…` : "Delete…", does: `deletes ${id}'s volumes (T-21)` }
    }
    case "untrusted":
      return { kind: "pretend", label: "Review and approve…", does: "shows the manifest's change, then approves it (T-22)" }
    case "hook-failed":
      return { kind: "pretend", label: "Run hook again", does: "runs the failed hook again (T-28)" }
    case "leftover":
      return {
        kind: "pretend",
        label: `Remove ${/^\d+/.exec(detail)?.[0] ?? ""} containers`.replace("  ", " "),
        does: "removes the leftover containers (T-20)",
      }
    default:
      return gone ? undefined : { kind: "link", to: "/doctor", label: "Look" }
  }
}

const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** The finding in one line, its cause named once. */
function whatFor(cause: string, title: string, detail: string): string {
  switch (cause) {
    case "hook-failed":
      return `Hook failed: ${detail}`
    case "port-taken":
      return detail
    case "folder-gone":
      return cap(detail)
    case "orphan-data":
      return `Nobody owns it: ${detail}`
    case "untrusted":
      return "Manifest changed since it was approved"
    case "leftover":
      return `Leftover: ${detail}`
    default:
      return `${title}: ${detail}`
  }
}

/** Everything that needs you, worst first, one row per object. */
export function troubles(snap: Snapshot | undefined, doctor: DoctorReport | undefined): Trouble[] {
  const by = new Map<string, Trouble>()
  const add = (t: Trouble) => {
    const had = by.get(t.key)
    if (!had) return void by.set(t.key, t)
    // Keep the worse one; count the other.
    const [keep, drop] = rank[t.tone] < rank[had.tone] ? [t, had] : [had, t]
    by.set(t.key, { ...keep, more: keep.more + drop.more + 1 })
  }
  for (const f of doctor?.findings ?? []) {
    for (const t of f.previews ?? []) {
      add({
        key: t.id,
        name: t.id,
        to: t.gone ? undefined : pagePath(t.id),
        tone: f.status === "fail" ? "bad" : "warn",
        word: f.status === "fail" ? "Broken" : "Look",
        what: whatFor(f.cause, f.title, t.detail),
        fix: fixFor(f.cause, t.id, !!t.gone, t.detail),
        more: 0,
      })
    }
  }
  // Broken previews Doctor didn't name (a crashed service, unhealthy).
  for (const r of snap?.previews ?? []) {
    if (classify(r.state).kind !== "failing" || by.has(r.id)) continue
    by.set(r.id, {
      key: r.id,
      name: r.id,
      to: pagePath(r.id),
      tone: "bad",
      word: "Broken",
      what: r.trouble ?? r.state,
      fix: { kind: "restart", id: r.id, label: "Restart" },
      more: 0,
    })
  }
  for (const c of doctor?.machine ?? []) {
    if (c.status === "ok") continue
    by.set(`mac:${c.name}`, {
      key: `mac:${c.name}`,
      name: c.name,
      to: "/doctor",
      tone: c.status === "fail" ? "bad" : "warn",
      word: c.status === "fail" ? "Broken" : "Look",
      what: c.detail,
      fix: { kind: "link", to: "/doctor", label: "Look" },
      more: 0,
    })
  }
  return [...by.values()].sort((a, b) => rank[a.tone] - rank[b.tone] || a.name.localeCompare(b.name))
}

export interface Counts {
  byKind: Record<Kind, number>
  total: number
  memory: number
  top: { id: string; bytes: number }[]
}

export function counts(rows: Row[] | null | undefined): Counts {
  const byKind = { failing: 0, starting: 0, running: 0, asleep: 0, stopped: 0, down: 0, unknown: 0 }
  let memory = 0
  const top: { id: string; bytes: number }[] = []
  for (const r of rows ?? []) {
    byKind[classify(r.state).kind]++
    const b = memBytes(r.memory)
    memory += b
    if (b) top.push({ id: r.id, bytes: b })
  }
  top.sort((a, b) => b.bytes - a.bytes)
  return { byKind, total: (rows ?? []).length, memory, top }
}

export interface ProjectLine {
  project: string
  previews: Row[]
  memory: number
  worst: Kind
}

const kindRank: Record<Kind, number> = { failing: 0, starting: 1, running: 2, asleep: 3, stopped: 4, down: 5, unknown: 6 }

/** One line per project: its previews' states and memory, trouble first. */
export function projects(rows: Row[] | null | undefined): ProjectLine[] {
  const by = new Map<string, ProjectLine>()
  for (const r of rows ?? []) {
    const p = by.get(r.project) ?? { project: r.project, previews: [], memory: 0, worst: "unknown" as Kind }
    p.previews.push(r)
    p.memory += memBytes(r.memory)
    const k = classify(r.state).kind
    if (kindRank[k] < kindRank[p.worst]) p.worst = k
    by.set(r.project, p)
  }
  return [...by.values()].sort((a, b) => kindRank[a.worst] - kindRank[b.worst] || a.project.localeCompare(b.project))
}

/** Providers and their shared services, with who uses them, names once. */
export function providers(shared: SharedService[] | undefined): { provider: string; services: string[]; users: string[]; asleep: boolean }[] {
  const by = new Map<string, { provider: string; services: string[]; users: Set<string>; asleep: boolean }>()
  for (const s of shared ?? []) {
    const p = by.get(s.provider) ?? { provider: s.provider, services: [], users: new Set<string>(), asleep: s.asleep }
    p.services.push(s.service)
    for (const u of s.users ?? []) if (!u.state.startsWith("down")) p.users.add(u.id)
    by.set(s.provider, p)
  }
  return [...by.values()].map((p) => ({ ...p, users: [...p.users].sort() })).sort((a, b) => a.provider.localeCompare(b.provider))
}

/** The last few finished actions, newest first. */
export function recent(entries: Activity[] | null | undefined, n = 5): Activity[] {
  return [...(entries ?? [])].sort((a, b) => b.started.localeCompare(a.started)).slice(0, n)
}

// The popup's decisions, without React or chrome.*, so they can be tested:
// which backends a tab can switch to, which previews the short list shows,
// and what the tab's one problem line says. Which dashboard tab to reuse is
// the service worker's (extension/src/lib/dashboard.ts).

import type { HostInfo, Row, RuleRow, Snapshot } from "@/lib/api-types"
import { classify, kindOrder, type Kind, type StateLook } from "@/lib/states"

/** The header a tab sends to one hostname (extension/src/lib/state.ts). */
export interface TabHeader {
  host: string
  name: string
  value: string
  target: string
  ruleId: number
}

/** The header the popup uses for rules it makes. */
export const SWITCH_HEADER = "X-Preview"

export const slugOf = (id: string) => (id.includes("/") ? id.slice(id.indexOf("/") + 1) : id)

export function hostnameOf(url: string | undefined): string | undefined {
  if (!url) return undefined
  try {
    const u = new URL(url)
    if (u.protocol !== "https:" && u.protocol !== "http:") return undefined
    return u.hostname.toLowerCase()
  } catch {
    return undefined
  }
}

export function findHost(snap: Snapshot | undefined, url: string | undefined): HostInfo | undefined {
  const host = hostnameOf(url)
  if (!snap || !host || host === "preview.localhost") return undefined
  return (snap.hosts ?? []).find((h) => h.host === host)
}

export function rowOf(snap: Snapshot | undefined, id: string | undefined): Row | undefined {
  return id ? (snap?.previews ?? []).find((r) => r.id === id) : undefined
}

// ---- backends ----

export interface Backend {
  id: string // the preview that answers
  label: string // "its own" for the tab's own preview, else the slug
  look: StateLook
  own: boolean
  /** The header rule that sends this tab to it; none yet for a preview the popup can add one for. */
  rule?: RuleRow
  on: boolean
}

const sameHeader = (r: RuleRow, h: TabHeader | undefined) =>
  !!h && !!r.header && r.header.name.toLowerCase() === h.name.toLowerCase() && r.header.value === h.value

/** Header-only rules on a hostname: the backends a tab can pick by sending a header. */
export function headerRules(snap: Snapshot | undefined, host: string): RuleRow[] {
  return (snap?.routes ?? []).filter((r) => r.host === host && r.header && !r.path && !r.cookie)
}

/**
 * backendsFor lists what can answer this tab's hostname: its own preview
 * first, then previews that already have a header rule, then the project's
 * other previews (a rule is added when one is picked), running ones before
 * the rest. Removed previews are left out.
 */
export function backendsFor(snap: Snapshot | undefined, info: HostInfo, active: TabHeader | undefined): Backend[] {
  const rules = headerRules(snap, info.host)
  const activeRule = rules.find((r) => sameHeader(r, active))
  const own: Backend = { id: info.id, label: "its own", look: classify(rowOf(snap, info.id)?.state), own: true, on: !activeRule }
  const seen = new Set([info.id])
  const withRule: Backend[] = []
  for (const r of rules) {
    if (seen.has(r.target)) continue
    seen.add(r.target)
    withRule.push({ id: r.target, label: slugOf(r.target), look: classify(rowOf(snap, r.target)?.state), own: false, rule: r, on: r === activeRule })
  }
  const others: Backend[] = (snap?.previews ?? [])
    .filter((p) => p.project === info.project && !seen.has(p.id) && !p.state.startsWith("down"))
    .map((p) => ({ id: p.id, label: slugOf(p.id), look: classify(p.state), own: false, on: false }))
    .sort((a, b) => kindOrder2(a.look.kind) - kindOrder2(b.look.kind) || a.label.localeCompare(b.label))
  return [own, ...withRule, ...others]
}

/** The preview the "This tab" card shows: the picked backend, or the tab's
 * own when its header matches no rule (a stale header). */
export function cardPreview(snap: Snapshot | undefined, info: HostInfo | undefined, active: TabHeader | undefined): string | undefined {
  if (!info) return undefined
  return (backendsFor(snap, info, active).find((b) => b.on) ?? { id: info.id }).id
}

// For picking a backend, working ones come first.
const pickOrder: Record<Kind, number> = { running: 0, starting: 1, asleep: 2, failing: 3, stopped: 4, down: 5, unknown: 6 }
const kindOrder2 = (k: Kind) => pickOrder[k]

/** Up to three backends fit a segmented control; more get a list with a search field. */
export const control = (n: number): "none" | "segmented" | "list" => (n <= 1 ? "none" : n <= 3 ? "segmented" : "list")

export function filterBackends(bs: Backend[], q: string): Backend[] {
  const s = q.trim().toLowerCase()
  if (!s) return bs
  return bs.filter((b) => b.on || b.label.toLowerCase().includes(s) || b.id.toLowerCase().includes(s))
}

/** The line under the switch: what picking (or having picked) it means. */
export function backendNote(b: Backend, ownSlug: string, wakeSeconds: number | undefined): string {
  if (b.own) return `Uses ${ownSlug}'s own backend.`
  if (b.look.kind === "asleep") {
    const about = wakeSeconds ? `, about ${Math.max(1, Math.round(wakeSeconds))} s` : ""
    return `${b.label} is asleep: picking it wakes it${about}. Only this tab.`
  }
  if (b.look.kind === "failing") return `${b.label} is failing. Only this tab.`
  if (b.look.kind === "stopped" || b.look.kind === "down") return `${b.label} is ${b.look.word.toLowerCase()}: start it to use it. Only this tab.`
  return "Only this tab. Other tabs keep their own."
}

/** The header the popup's rule for a target sends. */
export const headerFor = (b: Backend) =>
  b.rule?.header ? { name: b.rule.header.name, value: b.rule.header.value } : { name: SWITCH_HEADER, value: slugOf(b.id) }

// ---- the tab's one fix ----

/** The one button that fixes the state of the preview answering this tab:
 * Wake when asleep, Start when stopped, Restart when broken. */
export function tabFix(kind: Kind): "wake" | "start" | "restart" | undefined {
  if (kind === "asleep") return "wake"
  if (kind === "stopped") return "start"
  if (kind === "failing") return "restart"
  return undefined
}

// ---- the short list ----

export interface ListRow {
  row: Row
  look: StateLook
  thisTab: boolean
  /** Under the name: the state's word (none for running) and what else is worth saying. */
  sub: string
  action?: "sleep" | "wake" | "start" | "restart"
}

export function rowAction(kind: Kind): ListRow["action"] {
  if (kind === "asleep") return "wake"
  if (kind === "stopped") return "start"
  // Broken: Restart fixes it; Sleep would only hide it.
  if (kind === "failing") return "restart"
  if (kind === "running") return "sleep"
  return undefined
}

/**
 * shortList orders previews for the popup by project, so each project's
 * heading shows once: this tab's project first, then projects with a failing
 * (then a changing) preview, then by name; inside a project, failing before
 * changing before running before the rest, then by name. At most `limit` rows.
 */
export function shortList(
  snap: Snapshot | undefined,
  tabProject: string | undefined,
  tabPreview: string | undefined,
  limit = 6,
): { rows: ListRow[]; total: number } {
  const all = snap?.previews ?? []
  const items = all.map((row): ListRow => {
    const look = classify(row.state)
    const thisTab = row.id === tabPreview
    const word = look.kind === "running" ? "" : look.kind === "failing" ? look.detail || look.word : look.word
    const bits = [word, thisTab ? "this tab" : "", row.branch ?? ""].filter(Boolean)
    return { row, look, thisTab, sub: bits.join(" · "), action: rowAction(look.kind) }
  })
  const rank = new Map<string, number>()
  for (const r of items) rank.set(r.row.project, Math.min(rank.get(r.row.project) ?? 99, kindOrder[r.look.kind]))
  const rows = items.sort(
    (a, b) =>
      Number(b.row.project === tabProject) - Number(a.row.project === tabProject) ||
      rank.get(a.row.project)! - rank.get(b.row.project)! ||
      a.row.project.localeCompare(b.row.project) ||
      kindOrder[a.look.kind] - kindOrder[b.look.kind] ||
      a.row.id.localeCompare(b.row.id),
  )
  return { rows: rows.slice(0, limit), total: all.length }
}

/** The popup's list: up to `limit` previews other than this tab's own,
 * in shortList's order; `total` counts every preview. */
export function others(snap: Snapshot | undefined, tabProject: string | undefined, tabPreview: string | undefined, limit = 4) {
  const { rows, total } = shortList(snap, tabProject, tabPreview, Number.MAX_SAFE_INTEGER)
  return { rows: rows.filter((r) => r.row.id !== tabPreview).slice(0, limit), total }
}

// ---- the dashboard ----

export function previewPage(id: string, tab?: "logs" | "settings"): string {
  return `/p/${id.split("/").map(encodeURIComponent).join("/")}${tab ? `/${tab}` : ""}`
}

/** The pairing code as typed: upper case, the dash added, at most XXXX-XXXX. */
export function formatCode(s: string): string {
  const c = s
    .toUpperCase()
    .replace(/[^A-Z0-9]/g, "")
    .slice(0, 8)
  return c.length > 4 ? `${c.slice(0, 4)}-${c.slice(4)}` : c
}

// What ⌘K can jump to: every preview, service and address in the snapshot,
// the shared services, and the app's actions. Pure, so it is tested.

import type { SharedService, Snapshot } from "./api-types"
import { pagePath } from "./api"

export type JumpKind = "preview" | "service" | "address" | "shared" | "action"

export interface JumpItem {
  key: string
  kind: JumpKind
  label: string
  hint?: string // muted, on the right: a state, the preview a service is in
  to?: string // a page of the app
  href?: string // an address, opened in a new tab
  action?: string // an action's name, run by the shell
  words: string // what a query matches, lower case
}

export interface JumpAction {
  action: string
  label: string
  words?: string
}

const kindOrder: Record<JumpKind, number> = { preview: 0, shared: 1, service: 2, address: 3, action: 4 }

export function jumpItems(snap: Snapshot | undefined, shared: SharedService[] | undefined, actions: JumpAction[]): JumpItem[] {
  const out: JumpItem[] = []
  for (const r of snap?.previews ?? []) {
    const to = pagePath(r.id)
    out.push({ key: `p:${r.id}`, kind: "preview", label: r.id, hint: r.branch, to, words: `${r.id} ${r.branch ?? ""}`.toLowerCase() })
    for (const name of Object.keys(r.urls ?? {}).sort()) {
      out.push({ key: `s:${r.id}:${name}`, kind: "service", label: name, hint: r.id, to, words: `${name} ${r.id}`.toLowerCase() })
    }
  }
  const seen = new Set<string>()
  for (const h of snap?.hosts ?? []) {
    // A host is listed once, under the preview that serves it; a database's
    // isn't offered: nothing a browser can open answers there.
    if (h.shared || h.no_http || seen.has(h.host)) continue
    seen.add(h.host)
    out.push({
      key: `a:${h.host}`,
      kind: "address",
      label: h.host,
      hint: h.id,
      href: `https://${h.host}`,
      words: `${h.host} ${h.id} ${h.service}`.toLowerCase(),
    })
  }
  for (const s of shared ?? []) {
    out.push({
      key: `sh:${s.provider}:${s.service}`,
      kind: "shared",
      label: s.service,
      hint: s.provider,
      to: "/shared",
      words: `${s.service} ${s.provider} shared`.toLowerCase(),
    })
  }
  for (const a of actions) {
    out.push({ key: `x:${a.action}`, kind: "action", label: a.label, action: a.action, words: `${a.label} ${a.words ?? ""}`.toLowerCase() })
  }
  return out
}

/** The items a query finds, best first. Every word of the query must match. */
export function findItems(items: JumpItem[], query: string, limit = 50): JumpItem[] {
  const q = query.trim().toLowerCase()
  const words = q.split(/\s+/).filter(Boolean)
  const score = (it: JumpItem) => {
    const label = it.label.toLowerCase()
    if (label === q) return 0
    if (label.startsWith(q) || label.split(/[/.]/).some((part) => part.startsWith(q))) return 1
    if (label.includes(q)) return 2
    return 3
  }
  return items
    .filter((it) => words.every((w) => it.words.includes(w)))
    .map((it, i) => ({ it, i, s: q ? score(it) : 0 }))
    .sort((a, b) => a.s - b.s || kindOrder[a.it.kind] - kindOrder[b.it.kind] || a.i - b.i)
    .slice(0, limit)
    .map((x) => x.it)
}

export const kindLabel: Record<JumpKind, string> = { preview: "Previews", shared: "Shared", service: "Services", address: "Addresses", action: "Actions" }

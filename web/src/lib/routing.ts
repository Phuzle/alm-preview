// The Routing page's logic: a rule's condition in words, the fixed
// addresses, and the lookup's query in the page's URL.

import type { HostInfo, Match } from "./api-types"

type Cond = { path?: string; header?: Match; cookie?: Match }

/** What a rule matches on, as the Rules table's When column says it. */
export function whenText(r: Cond): string {
  const parts: string[] = []
  if (r.path) parts.push(`${r.path}/*`)
  if (r.header) parts.push(`${r.header.name}: ${r.header.value}`)
  if (r.cookie) parts.push(`cookie ${r.cookie.name}=${r.cookie.value}`)
  return parts.join(" · ") || "always"
}

/** Fixed addresses (a project's, or a service's host: in its manifest), by address. */
export function fixedHosts(hosts: HostInfo[] | null | undefined): HostInfo[] {
  return (hosts ?? []).filter((h) => h.fixed && !h.shared).sort((a, b) => a.host.localeCompare(b.host))
}

/** The lookup in the page's URL: ?url=…&header=NAME:%20VALUE. */
export function readQuery(search: string): { url: string; header: string } {
  const q = new URLSearchParams(search)
  return { url: q.get("url") ?? "", header: q.get("header") ?? "" }
}

export function queryString(url: string, header: string): string {
  const q = new URLSearchParams()
  if (url.trim()) q.set("url", url.trim())
  if (header.trim()) q.set("header", header.trim())
  const s = q.toString()
  return s ? `?${s}` : ""
}

/** The API's resolve path for a lookup; null when there's nothing to look up. */
export function resolvePath(url: string, header: string): string | null {
  if (!url.trim()) return null
  return `/api/routes/resolve${queryString(url, header)}`
}

/** A header the API will take: NAME: VALUE, or nothing. */
export function headerProblem(header: string): string {
  if (!header.trim()) return ""
  const i = header.indexOf(":")
  return i > 0 ? "" : "Write it as NAME: VALUE"
}

/** What a new rule matches on (T-26): one condition, as the CLI takes it. */
export type RuleKind = "header" | "cookie" | "path"

export interface RuleForm {
  host: HostInfo | null // the address the rule goes on
  kind: RuleKind
  value: string // "NAME: VALUE", "NAME=VALUE" or "/path"
  to: string // the preview requests go to
  toService: string // its service; "" for its public one
}

/** The addresses a rule can go on: previews' own HTTP addresses and the
 * projects' addresses, not shared ones (route on the provider). */
export function ruleHosts(hosts: HostInfo[] | null | undefined): HostInfo[] {
  return (hosts ?? []).filter((h) => !h.shared && !h.no_http).sort((a, b) => a.host.localeCompare(b.host))
}

/** What's wrong with the form, in words; "" when it can be sent. */
export function ruleProblem(f: RuleForm): string {
  if (!f.host) return "Pick an address"
  const v = f.value.trim()
  if (!v) return f.kind === "path" ? "Give a path" : f.kind === "header" ? "Give a header" : "Give a cookie"
  if (f.kind === "path" && !v.startsWith("/")) return "A path starts with /"
  if (f.kind === "header") {
    const i = v.indexOf(":")
    if (i <= 0 || !v.slice(i + 1).trim()) return "Write it as NAME: VALUE"
  }
  if (f.kind === "cookie") {
    const i = v.indexOf("=")
    if (i <= 0 || i === v.length - 1) return "Write it as NAME=VALUE"
  }
  if (!f.to) return "Pick where requests go"
  if (!f.host.current && f.to === f.host.id && (f.toService || f.host.service) === f.host.service) return "That's where they go already"
  return ""
}

/** The API's body for POST /api/routes. */
export function ruleBody(f: RuleForm): Record<string, string | boolean> {
  const h = f.host!
  const b: Record<string, string | boolean> = { id: h.id, to: f.toService ? `${f.to}.${f.toService}` : f.to }
  if (h.current) b.current = true
  else b.service = h.service
  b[f.kind] = f.value.trim()
  return b
}

const quote = (s: string) => (/^[\w./:=@-]+$/.test(s) ? s : `'${s.replaceAll("'", "'\\''")}'`)

/** The same rule as a command, for the confirm. */
export function ruleCommand(f: RuleForm): string {
  const h = f.host!
  const to = f.toService ? `${f.to}.${f.toService}` : f.to
  const where = h.current ? " --current" : ` --service ${h.service}`
  return `alm pv route ${h.id} --to ${to} --${f.kind} ${quote(f.value.trim())}${where}`
}

/** The rule in one sentence: which requests go where. */
export function ruleSentence(f: RuleForm): string {
  const h = f.host!
  const v = f.value.trim()
  const when = f.kind === "path" ? `under ${v}` : f.kind === "header" ? `with the header ${v}` : `with the cookie ${v}`
  const to = f.toService ? `${f.to}'s ${f.toService}` : f.to
  return `Requests to ${h.host} ${when} go to ${to}.`
}

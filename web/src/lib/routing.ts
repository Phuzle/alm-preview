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

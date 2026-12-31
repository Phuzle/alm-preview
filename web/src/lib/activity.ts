// Words for the activity log (GET /api/activity): what an entry is doing or
// did, how long it has taken, and who started it. Targets are untrusted
// text: these only build strings, which React renders as text.
import type { Activity } from "./api-types"

const verbs: Record<string, [running: string, done: string, failed: string]> = {
  start: ["Starting", "Started", "Couldn't start"],
  stop: ["Stopping", "Stopped", "Couldn't stop"],
  restart: ["Restarting", "Restarted", "Couldn't restart"],
  sleep: ["Putting to sleep", "Put to sleep", "Couldn't put to sleep"],
  wake: ["Waking", "Woke", "Couldn't wake"],
  use: ["Switching to", "Switched to", "Couldn't switch to"],
  remove: ["Removing", "Removed", "Couldn't remove"],
  shared: ["Changing shared service", "Changed shared service", "Couldn't change shared service"],
  "shared-sleep": ["Putting to sleep shared service", "Put to sleep shared service", "Couldn't put to sleep shared service"],
  "shared-wake": ["Waking shared service", "Woke shared service", "Couldn't wake shared service"],
  "shared-restart": ["Restarting shared service", "Restarted shared service", "Couldn't restart shared service"],
  // One service of a preview (T-19): the title is the service.
  "service-start": ["Starting", "Started", "Couldn't start"],
  "service-stop": ["Stopping", "Stopped", "Couldn't stop"],
  "service-restart": ["Restarting", "Restarted", "Couldn't restart"],
  "service-remove": ["Removing", "Removed", "Couldn't remove"],
  // Its target is the volume (T-21).
  "data-delete": ["Deleting volume", "Deleted volume", "Couldn't delete volume"],
  // Its target is the preview (T-20).
  // Doctor's fixes (T-22): trust's target is the preview; gc's is "gc".
  trust: ["Approving the manifest of", "Approved the manifest of", "Couldn't approve the manifest of"],
  gc: [
    "Removing previews whose folder or branch is gone",
    "Removed previews whose folder or branch is gone",
    "Couldn't remove previews whose folder or branch is gone",
  ],
  "leftovers-remove": ["Removing leftover containers of", "Removed leftover containers of", "Couldn't remove leftover containers of"],
}

/** What a service action acted on: "api", or "sessions-db's container". */
const serviceObject = (a: Pick<Activity, "kind" | "title">) => (a.kind === "service-remove" ? `${a.title}'s container` : (a.title ?? ""))

/** Is it a shared service's action (its target is the service's name)? */
export const isShared = (kind: string) => kind === "shared" || kind.startsWith("shared-")

/** The part after the project: "shop/payments" → "payments". */
export function shortTarget(target: string): string {
  const i = target.indexOf("/")
  return i >= 0 ? target.slice(i + 1) : target
}

/** A hook run again (T-28) names itself: its title is "Run on_create of
 * shop/a again". */
function rerunWords(a: Pick<Activity, "outcome" | "title">): string {
  const what = (a.title ?? "a hook").replace(/^Run (.*) again$/, "$1")
  if (a.outcome === "running") return `Running ${what} again…`
  return a.outcome === "failed" ? `${what} failed again` : `Ran ${what} again`
}

/** "Waking payments…", "Woke shop/payments", "Couldn't wake shop/payments". */
export function describe(a: Pick<Activity, "kind" | "target" | "outcome" | "title">, short = false): string {
  if (a.kind === "hook-rerun") return rerunWords(a)
  const known = verbs[a.kind]
  // A kind this app has no words for: the caller's own title, if it gave one.
  if (!known && a.title) return a.outcome === "running" ? `${a.title}…` : a.outcome === "failed" ? `Failed: ${a.title}` : a.title
  const v = known ?? [`Running ${a.kind} on`, `Ran ${a.kind} on`, `${a.kind} failed on`]
  if (a.kind === "gc") return a.outcome === "running" ? `${v[0]}…` : a.outcome === "failed" ? v[2] : v[1]
  let t = short ? shortTarget(a.target) : a.target
  if (a.kind.startsWith("service-") && a.title) t = `${serviceObject(a)} ${a.kind === "service-remove" ? "from" : "of"} ${t}`
  if (a.outcome === "running") return `${v[0]} ${t}…`
  return `${a.outcome === "failed" ? v[2] : v[1]} ${t}`
}

/** A duration in words: "4 s", "1 min 5 s", "2 h 3 min". */
export function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000))
  if (s < 60) return `${s} s`
  const m = Math.floor(s / 60)
  if (m < 60) return s % 60 ? `${m} min ${s % 60} s` : `${m} min`
  const h = Math.floor(m / 60)
  return m % 60 ? `${h} h ${m % 60} min` : `${h} h`
}

/** How long it ran, or has been running at now. */
export function took(a: Pick<Activity, "started" | "finished">, now: number): string {
  const end = a.finished ? Date.parse(a.finished) : now
  return duration(end - Date.parse(a.started))
}

/** "just now", "5 min ago", "3 h ago", "2 days ago". */
export function ago(iso: string, now: number): string {
  const s = Math.round((now - Date.parse(iso)) / 1000)
  if (s < 45) return "just now"
  const m = Math.round(s / 60)
  if (m < 60) return `${m} min ago`
  const h = Math.round(m / 60)
  if (h < 36) return `${h} h ago`
  return `${Math.round(h / 24)} days ago`
}

export const whoWords: Record<string, string> = {
  app: "from the dashboard",
  extension: "from the extension",
  cli: "from the terminal",
  service: "by the service",
}

export function who(w: string): string {
  return whoWords[w] ?? `by ${w}`
}

/** The entries split as the page shows them: running ones, then history. */
export function split(entries: Activity[] | null | undefined): { running: Activity[]; done: Activity[] } {
  const running: Activity[] = []
  const done: Activity[] = []
  for (const a of entries ?? []) (a.outcome === "running" ? running : done).push(a)
  return { running, done }
}

/** The address of one entry on the Activity page: it opens that row. */
export const activityPath = (id: string) => `/activity?a=${encodeURIComponent(id)}`

/** The entry's verb alone, for the table's What column: "Waking", "Woke",
 * "Couldn't wake". */
export function action(a: Pick<Activity, "kind" | "outcome" | "title">): string {
  if (a.kind === "hook-rerun") return rerunWords(a).replace(/…$/, "")
  const known = verbs[a.kind]
  if (!known) return a.title || a.kind
  const v = a.outcome === "running" ? known[0] : a.outcome === "failed" ? known[2] : known[1]
  // One service of the preview the Preview column shows: name the service.
  if (a.kind.startsWith("service-") && a.title) return `${v} ${serviceObject(a)}`
  // "Couldn't put to sleep shared service" reads fine; drop the noun the Preview column shows.
  return v.replace(/ shared service$/, "").replace(/ (to|of)$/, "")
}

/** A kind as a filter choice: "Wake", "Shared service: restart". */
export function kindLabel(kind: string): string {
  if (kind.startsWith("service-")) return `One service: ${kind.slice(8)}`
  if (kind === "data-delete") return "Delete data"
  if (kind === "leftovers-remove") return "Remove leftovers"
  if (kind === "trust") return "Approve manifest"
  if (kind === "gc") return "Remove gone previews"
  if (kind === "hook-rerun") return "Run a hook again"
  const shared = kind.startsWith("shared-") ? kind.slice(7) : kind === "shared" ? "change" : ""
  const word = shared || kind
  const label = word === "use" ? "Switch" : word.charAt(0).toUpperCase() + word.slice(1)
  return shared ? `Shared service: ${label.toLowerCase()}` : label
}

export interface ActivityFilter {
  kind: string // "" for all
  preview: string // a target, "" for all
  failed: boolean
}

/** The filter from the page's URL. */
export function readFilter(q: URLSearchParams): ActivityFilter {
  return { kind: q.get("kind") ?? "", preview: q.get("preview") ?? "", failed: q.get("failed") === "1" }
}

/** The entries the filter keeps: running ones first, then newest first. */
export function filterActivity(entries: Activity[] | null | undefined, f: ActivityFilter): Activity[] {
  return (entries ?? [])
    .filter((a) => (!f.kind || a.kind === f.kind) && (!f.preview || a.target === f.preview) && (!f.failed || a.outcome === "failed"))
    .sort((a, b) => Number(b.outcome === "running") - Number(a.outcome === "running") || b.started.localeCompare(a.started))
}

/** The kinds and targets present, sorted, for the filter menus. */
export function choices(entries: Activity[] | null | undefined): { kinds: string[]; previews: string[] } {
  const kinds = new Set<string>()
  const previews = new Set<string>()
  for (const a of entries ?? []) {
    kinds.add(a.kind)
    if (a.target) previews.add(a.target)
  }
  return { kinds: [...kinds].sort(), previews: [...previews].sort() }
}

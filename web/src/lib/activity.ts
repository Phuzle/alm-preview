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
}

/** Is it a shared service's action (its target is the service's name)? */
export const isShared = (kind: string) => kind === "shared" || kind.startsWith("shared-")

/** The part after the project: "shop/payments" → "payments". */
export function shortTarget(target: string): string {
  const i = target.indexOf("/")
  return i >= 0 ? target.slice(i + 1) : target
}

/** "Waking payments…", "Woke shop/payments", "Couldn't wake shop/payments". */
export function describe(a: Pick<Activity, "kind" | "target" | "outcome" | "title">, short = false): string {
  const known = verbs[a.kind]
  // A kind this app has no words for: the caller's own title, if it gave one.
  if (!known && a.title) return a.outcome === "running" ? `${a.title}…` : a.outcome === "failed" ? `Failed: ${a.title}` : a.title
  const v = known ?? [`Running ${a.kind} on`, `Ran ${a.kind} on`, `${a.kind} failed on`]
  const t = short ? shortTarget(a.target) : a.target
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

/** The address of one entry on the Activity page. */
export const activityPath = (id: string) => `/activity#a-${encodeURIComponent(id)}`

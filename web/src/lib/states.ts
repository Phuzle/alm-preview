// What a preview's state word (from `pv ls`, internal/preview) means for
// the page: one kind for colour and filters, and a word to show.

export type Kind = "failing" | "starting" | "running" | "asleep" | "stopped" | "down" | "unknown"

export interface StateLook {
  kind: Kind
  word: string // shown next to the dot
  detail: string // the API's own words, when they say more
}

export function classify(state: string | undefined | null): StateLook {
  const s = (state ?? "").trim()
  // The API's words are kept only when they say more than ours ("unhealthy (1)").
  const look = (kind: Kind, word: string): StateLook => ({ kind, word, detail: /[(,]/.test(s) ? s : "" })
  if (s === "" || s === "not known") return { kind: "unknown", word: "Not known", detail: "" }
  if (s.startsWith("failed") || s.startsWith("unhealthy") || s.startsWith("partial")) return look("failing", "Failing")
  if (s === "sleeping (waking)") return look("starting", "Waking")
  if (s.startsWith("starting")) return look("starting", "Starting")
  if (s === "running") return look("running", "Running")
  if (s.startsWith("sleeping")) return look("asleep", "Asleep")
  if (s === "stopped") return look("stopped", "Stopped")
  if (s.startsWith("down")) return look("down", "Down")
  if (s === "no containers") return look("stopped", "No containers")
  return look("unknown", s)
}

// Failing first, then what is changing, then the rest.
export const kindOrder: Record<Kind, number> = { failing: 0, starting: 1, running: 2, asleep: 3, stopped: 4, down: 5, unknown: 6 }

export const filters = ["all", "running", "asleep", "broken"] as const
export type Filter = (typeof filters)[number]

/** The filter in the page's address; the old "failing" means broken. */
export function parseFilter(v: string | null): Filter {
  if (v === "failing") return "broken"
  return (filters as readonly string[]).includes(v ?? "") ? (v as Filter) : "all"
}

export function matchesFilter(kind: Kind, f: Filter): boolean {
  if (f === "all") return true
  if (f === "running") return kind === "running" || kind === "starting"
  if (f === "broken") return kind === "failing"
  return kind === f
}

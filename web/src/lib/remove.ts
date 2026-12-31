// The remove page's logic (W1c): what the list shows, and the button that
// says what it does. The list itself comes from the API's dry run
// (GET /api/previews/{id}/remove), computed by the code the removal runs.

import type { Item, RemovePlan } from "./api-types"

/** Sizes as Docker prints them: decimal units. */
export function formatBytes(b: number): string {
  if (b >= 1e12) return `${(b / 1e12).toFixed(1)} TB`
  if (b >= 1e9) return `${(b / 1e9).toFixed(1)} GB`
  if (b >= 1e6) return `${Math.round(b / 1e6)} MB`
  if (b >= 1e3) return `${Math.round(b / 1e3)} kB`
  return `${Math.round(b)} B`
}

/** An item's size in the page's one format: from its bytes when known,
 * else Docker's own text. */
export function sizeOf(it: Pick<Item, "size" | "bytes"> | undefined): string {
  if (!it) return ""
  if (it.bytes) return formatBytes(it.bytes)
  return it.size ?? ""
}

const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`

export interface Group {
  kind: string
  title: string
  items: Item[]
}

const titles: [string, string][] = [
  ["container", "Containers"],
  ["link", "Addresses"],
  ["rule", "Route rules"],
  ["hook", "Hooks it runs"],
  ["volume", "Volumes"],
  ["image", "Images"],
]

/** The plan's items by kind, in a fixed order; unknown kinds last. */
export function groups(items: Item[] | null | undefined): Group[] {
  const all = items ?? []
  const out: Group[] = []
  for (const [kind, title] of titles) {
    const its = all.filter((i) => i.kind === kind)
    if (its.length) out.push({ kind, title, items: its })
  }
  const known = new Set(titles.map(([k]) => k))
  for (const it of all) {
    if (known.has(it.kind)) continue
    let g = out.find((x) => x.kind === it.kind)
    if (!g) out.push((g = { kind: it.kind, title: it.kind, items: [] }))
    g.items.push(it)
  }
  return out
}

/** What the button says: exactly what it does. */
export function buttonLabel(plan: RemovePlan): string {
  const items = plan.items ?? []
  const n = items.filter((i) => i.kind === "container").length
  const what = n > 0 ? `Remove ${plural(n, "container")}` : "Remove its record"
  if (!plan.data) return `${what}, keep data`
  const data = items.filter((i) => i.kind === "volume" || i.kind === "image")
  if (data.length === 0) return `${what} (no data to delete)`
  const unsized = data.some((i) => !i.bytes)
  if (plan.bytes > 0 && !unsized) return `${what} and delete ${formatBytes(plan.bytes)}`
  return `${what} and delete ${countData(data)}${plan.bytes > 0 ? ` (at least ${formatBytes(plan.bytes)})` : ""}`
}

/** "2 volumes and 1 image". */
export function countData(items: Item[] | null | undefined): string {
  const its = (items ?? []).filter((i) => i.kind === "volume" || i.kind === "image")
  const vols = its.filter((i) => i.kind === "volume").length
  const imgs = its.length - vols
  return [vols && plural(vols, "volume"), imgs && plural(imgs, "image")].filter(Boolean).join(" and ")
}

/** A line for what stays when data is kept. */
export function keptLine(kept: Item[] | null | undefined): string {
  const k = kept ?? []
  if (k.length === 0) return "It has no volumes or images to keep."
  return `Kept: ${countData(k)}, so its data is there if it comes back.`
}

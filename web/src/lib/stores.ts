// The Data page's model (T-11 mockup; the API comes with T-12). A store is
// where a preview keeps data: a Docker volume of its own, or an area in a
// shared service (a Postgres or Mongo database, a ClickHouse database, a
// Vault path). Shapes here are the mock's (web/mock), not generated types.

export type StoreKind = "volume" | "postgres" | "mongo" | "clickhouse" | "vault"

/** What "Remove with data" does to a store. */
export type Removal = "deleted" | "on_purge" | "kept"

export interface Store {
  id: string // stable: "vol:NAME" or "KIND:PROVIDER:SERVICE:NAME"
  name: string // the volume, database or path
  kind: StoreKind
  owner: string // the preview whose data it is; "" when nothing claims it
  owner_gone?: string // a removed owner's ID, when the store outlived it
  in?: { provider: string; service: string } // the shared service it lives in
  size?: number // bytes, when Docker or the database says
  removal: Removal
  purge?: string // the on_purge command that deletes it
  created?: string
  mounted_by?: string[] // a volume's services
}

export interface StoreList {
  stores: Store[]
}

export const kindWord: Record<StoreKind, string> = {
  volume: "Volume",
  postgres: "Postgres database",
  mongo: "Mongo database",
  clickhouse: "ClickHouse database",
  vault: "Vault path",
}

/** Where it lives, in a few words: "Docker", "pg on shop/main". */
export function placeOf(s: Store): string {
  return s.in ? `${s.in.service} on ${s.in.provider}` : "Docker"
}

/** "Deleted with it", "on_purge drops it", "Kept". */
export function removalWord(s: Store): string {
  if (s.removal === "deleted") return "Deleted with it"
  if (s.removal === "on_purge") return "on_purge drops it"
  return "Kept"
}

/** 1.2 GB, 340 MB, 12 KB; "—" when not known. */
export function sizeText(bytes?: number): string {
  if (bytes === undefined) return "—"
  const units = ["B", "KB", "MB", "GB", "TB"]
  let v = bytes
  let i = 0
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  return `${v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`
}

export const storePath = (id: string) => `/data/${encodeURIComponent(id)}`

/** Nothing claims it: its owner was removed and it stayed. */
export const orphan = (s: Store) => !s.owner

export interface StoreGroup {
  key: string // a preview ID, a place, or "" for stores nobody owns
  title: string
  provider?: string // a place's preview, for its link
  stores: Store[]
  size?: number // undefined when no store's size is known
}

function group(stores: Store[], keyOf: (s: Store) => string, titleOf: (k: string, s: Store) => string): StoreGroup[] {
  const by = new Map<string, StoreGroup>()
  for (const s of stores) {
    const k = keyOf(s)
    const g: StoreGroup = by.get(k) ?? { key: k, title: titleOf(k, s), provider: s.in?.provider, stores: [] }
    g.stores.push(s)
    if (s.size !== undefined) g.size = (g.size ?? 0) + s.size
    by.set(k, g)
  }
  for (const g of by.values()) g.stores.sort((a, b) => a.name.localeCompare(b.name))
  // Trouble first (nobody's data), then by name.
  return [...by.values()].sort((a, b) => Number(a.key !== "") - Number(b.key !== "") || a.title.localeCompare(b.title))
}

/** Option A: a group per owner preview; stores nobody owns come first. */
export function byOwner(stores: Store[]): StoreGroup[] {
  return group(
    stores,
    (s) => s.owner,
    (k) => k || "Nobody's",
  ).map((g) => (g.key ? { ...g, provider: undefined } : g))
}

/** Option B: a group per place: Docker, then each shared service. Stores
 * nobody owns stay in their place, marked. */
export function byPlace(stores: Store[]): StoreGroup[] {
  const groups = group(
    stores,
    (s) => (s.in ? `${s.in.provider} ${s.in.service}` : "docker"),
    (_k, s) => (s.in ? `${s.in.service} · ${s.in.provider}` : "Docker volumes"),
  )
  // Docker first, then the shared services by name.
  return groups.sort((a, b) => Number(a.key !== "docker") - Number(b.key !== "docker") || a.title.localeCompare(b.title))
}

/** Stores whose name, owner or place contains q. */
export function narrowStores(stores: Store[], q: string): Store[] {
  const t = q.trim().toLowerCase()
  if (!t) return stores
  return stores.filter((s) => [s.name, s.owner, s.owner_gone ?? "", placeOf(s), kindWord[s.kind]].some((v) => v.toLowerCase().includes(t)))
}

export function totals(stores: Store[]): { count: number; size: number; orphans: number; orphanSize: number } {
  let size = 0
  let orphans = 0
  let orphanSize = 0
  for (const s of stores) {
    size += s.size ?? 0
    if (orphan(s)) {
      orphans++
      orphanSize += s.size ?? 0
    }
  }
  return { count: stores.length, size, orphans, orphanSize }
}

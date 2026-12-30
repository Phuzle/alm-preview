// The Data page's model. A store is where data stays: a Docker volume, or
// an area a preview keeps inside another preview's shared service (a
// database, a Vault path). The shapes are the API's (preview.Store).

import type { Store, StoreList } from "./api-types"

export type { Store, StoreList }

export const kindWord: Record<string, string> = {
  volume: "Volume",
  postgres: "Postgres database",
  mysql: "MySQL database",
  mongo: "Mongo database",
  clickhouse: "ClickHouse database",
  redis: "Redis database",
  vault: "Vault path",
}

export const kindOf = (s: Store) => kindWord[s.kind] ?? s.kind

/** Where it lives, in a few words: "Docker", "pg on shop/main". */
export function placeOf(s: Store): string {
  return s.provider ? `${s.service} on ${s.provider}` : "Docker"
}

/** What "Remove with data" does to it, in two words or so. on_purge's
 * effect isn't known: it says the hook runs, not that it drops the store. */
export function removalWord(s: Store): string {
  switch (s.removal) {
    case "deleted":
      return "Deleted with it"
    case "on_purge":
      return "on_purge runs"
    case "none":
      return "No preview"
    default:
      return "Kept"
  }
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

/** Nobody owns it: a volume left by a preview that is gone. */
export const orphan = (s: Store) => !s.owner

/** Why nobody owns it, in a line. */
export const orphanWhy = (s: Store) => (s.owner_gone ? `left by ${s.owner_gone}, a removed preview` : "no preview claims it")

export interface StoreGroup {
  key: string // a preview ID, a place, or "" for stores nobody owns
  title: string
  provider?: string // a place's preview, for its link
  service?: string
  providerGone?: boolean
  ownerDown?: boolean // an owner removed without its data
  stores: Store[]
  size?: number // undefined when no store's size is known
}

function group(stores: Store[], keyOf: (s: Store) => string, titleOf: (k: string, s: Store) => string): StoreGroup[] {
  const by = new Map<string, StoreGroup>()
  for (const s of stores) {
    const k = keyOf(s)
    const g: StoreGroup = by.get(k) ?? { key: k, title: titleOf(k, s), stores: [] }
    g.stores.push(s)
    if (s.size !== undefined) g.size = (g.size ?? 0) + s.size
    by.set(k, g)
  }
  for (const g of by.values()) g.stores.sort((a, b) => a.name.localeCompare(b.name))
  return [...by.values()]
}

/** By preview (the default): a group per owner; stores nobody owns come
 * first, then previews by name. */
export function byOwner(stores: Store[]): StoreGroup[] {
  return group(
    stores,
    (s) => s.owner ?? "",
    (k) => k || "Nobody's",
  )
    .map((g) => ({ ...g, ownerDown: g.stores.some((s) => s.owner_down) }))
    .sort((a, b) => Number(a.key !== "") - Number(b.key !== "") || a.title.localeCompare(b.title))
}

/** By where it lives: Docker volumes first, then each shared service. */
export function byPlace(stores: Store[]): StoreGroup[] {
  return group(
    stores,
    (s) => (s.provider ? `${s.provider} ${s.service}` : "docker"),
    (_k, s) => (s.provider ? `${s.service} · ${s.provider}` : "Docker volumes"),
  )
    .map((g) => {
      const s = g.stores[0]
      return s.provider ? { ...g, provider: s.provider, service: s.service, providerGone: s.provider_gone } : g
    })
    .sort((a, b) => Number(a.key !== "docker") - Number(b.key !== "docker") || a.title.localeCompare(b.title))
}

/** Stores whose name, owner, kind or place contains q. */
export function narrowStores(stores: Store[], q: string): Store[] {
  const t = q.trim().toLowerCase()
  if (!t) return stores
  return stores.filter((s) => [s.name, s.owner ?? "", s.owner_gone ?? "", placeOf(s), kindOf(s)].some((v) => v.toLowerCase().includes(t)))
}

/** size is undefined while no store's size is known. */
export function totals(stores: Store[]): { count: number; size?: number; orphans: number; orphanSize: number } {
  let size: number | undefined
  let orphans = 0
  let orphanSize = 0
  for (const s of stores) {
    if (s.size !== undefined) size = (size ?? 0) + s.size
    if (orphan(s)) {
      orphans++
      orphanSize += s.size ?? 0
    }
  }
  return { count: stores.length, size, orphans, orphanSize }
}

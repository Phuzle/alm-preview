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

/** Why the dashboard can't delete it now, or null when it can (T-21).
 * Volumes only, and only while nothing would miss them: nobody owns it,
 * or its owner is stopped or removed. ownerState is the owner's state as
 * the previews list says it; undefined while that list loads. The API
 * checks again, and also refuses a volume a container mounts. */
export function deleteBlock(s: Store, ownerState?: string): string | null {
  if (s.kind !== "volume") return `It's kept inside ${s.service} on ${s.provider}: drop it there`
  if (!s.owner || s.owner_down) return null
  if (ownerState === undefined) return `Checking ${s.owner}…`
  if (ownerState.startsWith("stopped") || ownerState.startsWith("down")) return null
  if (ownerState.startsWith("sleeping")) return `${s.owner} is asleep and wakes on the next request: stop it first`
  if (ownerState === "running") return `${s.owner} is running: stop it first`
  return `${s.owner} isn't stopped (${ownerState}): stop it first`
}

/** Whose it is, for the delete confirm. */
function whose(s: Store): string {
  if (s.owner) return s.owner_down ? `of ${s.owner}, removed with its data kept` : `of ${s.owner}`
  return s.owner_gone ? `left by ${s.owner_gone}, a removed preview` : "that no preview claims"
}

/** The delete confirm: names each volume and its size, and says it can't
 * be undone. */
export function deleteText(stores: Store[]): { title: string; body: string; button: string } {
  if (stores.length === 1) {
    const s = stores[0]
    const size = s.size !== undefined ? ` (${sizeText(s.size)})` : ""
    return {
      title: `Delete volume ${s.name}?`,
      body: `${s.name}${size}, ${whose(s)}, is deleted from Docker with everything in it. This can't be undone.`,
      button: "Delete volume",
    }
  }
  const sized = stores.filter((s) => s.size !== undefined)
  const total = sized.length ? ` (${sizeText(sized.reduce((n, s) => n + (s.size ?? 0), 0))})` : ""
  return {
    title: `Delete ${stores.length} volumes?`,
    body: `These ${stores.length} volumes${total} are deleted from Docker with everything in them. This can't be undone.`,
    button: `Delete ${stores.length} volumes`,
  }
}

/** How to drop an area yourself, inside its service: the statement to
 * run, or null for a volume. A Redis area's name is taken as a key prefix. */
export function dropCommand(s: Store): string | null {
  const n = s.name
  if (!n) return null
  switch (s.kind) {
    case "postgres":
      return `DROP DATABASE "${n.replaceAll('"', '""')}";`
    case "mysql":
      return `DROP DATABASE \`${n.replaceAll("`", "``")}\`;`
    case "clickhouse":
      return `DROP DATABASE \`${n.replaceAll("`", "\\`")}\`;`
    case "mongo":
      return `db.getSiblingDB(${JSON.stringify(n)}).dropDatabase()`
    case "redis":
      // A redis area is a database number (redis://host/3).
      return /^\d+$/.test(n) ? `redis-cli -n ${n} flushdb` : null
    case "vault":
      return `vault kv metadata delete '${n.replaceAll("'", "'\\''")}'`
    default:
      return null
  }
}

/** The previews' states by ID, for deleteBlock. */
export function statesOf(rows: { id: string; state: string }[] | undefined): Record<string, string> | undefined {
  if (!rows) return undefined
  return Object.fromEntries(rows.map((r) => [r.id, r.state]))
}

/** The volumes nobody owns that a Doctor "Data nobody owns" row stands
 * for: its link is /data?q=PROJECT, PROJECT being the removed preview's
 * compose project ("" for volumes no preview claims). */
export function orphansOf(stores: Store[] | null | undefined, link: string | undefined): Store[] {
  if (!stores || !link?.startsWith("/data?")) return []
  const from = new URLSearchParams(link.slice("/data?".length)).get("q") ?? ""
  return stores.filter((s) => s.kind === "volume" && !s.owner && (s.owner_gone ?? "") === from)
}

import { expect, test } from "bun:test"
import {
  byOwner,
  byPlace,
  deleteBlock,
  deleteText,
  dropCommand,
  kindOf,
  narrowStores,
  orphansOf,
  orphanWhy,
  placeOf,
  removalWord,
  sizeText,
  storePath,
  totals,
  type Store,
} from "./stores"

const st = (o: Partial<Store>): Store => ({ id: o.name ?? "x", name: "x", kind: "volume", owner: "shop/a", removal: "deleted", ...o })
const all = [
  st({ name: "pv-shop-a_db", size: 1000 }),
  st({ name: "shop_a", kind: "postgres", provider: "shop/main", service: "pg", removal: "on_purge", purge: "./drop.sh" }),
  st({ name: "secret/shop/a", kind: "vault", provider: "sso/main", service: "vault", provider_gone: true, removal: "kept" }),
  st({ name: "pv-shop-old_db", owner: undefined, owner_gone: "pv-shop-old", removal: "none", size: 2000 }),
  st({ name: "pv-docs-a_data", owner: "docs/a", owner_down: true, size: 0 }),
]

test("byOwner puts nobody's first, then previews by name", () => {
  const g = byOwner(all)
  expect(g.map((x) => x.key)).toEqual(["", "docs/a", "shop/a"])
  expect(g.map((x) => x.title)[0]).toBe("Nobody's")
  expect(g[2].stores.map((s) => s.name)).toEqual(["pv-shop-a_db", "secret/shop/a", "shop_a"])
  expect(g[2].size).toBe(1000)
  expect(g.map((x) => !!x.ownerDown)).toEqual([false, true, false])
})

test("byPlace puts Docker first, then each shared service", () => {
  const g = byPlace(all)
  expect(g.map((x) => x.title)).toEqual(["Docker volumes", "pg · shop/main", "vault · sso/main"])
  expect(g[0].size).toBe(3000)
  expect(g[1].size).toBeUndefined() // no size known: "—", not 0 B
  expect([g[1].provider, g[1].service, g[2].providerGone]).toEqual(["shop/main", "pg", true])
})

test("words and numbers", () => {
  expect(placeOf(all[1])).toBe("pg on shop/main")
  expect(placeOf(all[0])).toBe("Docker")
  expect(all.map(removalWord)).toEqual(["Deleted with it", "on_purge runs", "Kept", "No preview", "Deleted with it"])
  expect(kindOf(st({ kind: "cassandra" }))).toBe("cassandra")
  expect(orphanWhy(all[3])).toBe("left by pv-shop-old, a removed preview")
  expect(sizeText(undefined)).toBe("—")
  expect(sizeText(0)).toBe("0 B")
  expect(sizeText(1_400_000_000)).toBe("1.4 GB")
  expect(sizeText(340_000_000)).toBe("340 MB")
  expect(storePath("postgres:shop/main:pg:shop_a")).toBe("/data/postgres%3Ashop%2Fmain%3Apg%3Ashop_a")
  expect(totals(all)).toEqual({ count: 5, size: 3000, orphans: 1, orphanSize: 2000 })
  expect(totals([all[1]]).size).toBeUndefined()
})

test("narrowStores matches name, owner, the gone owner, kind and place", () => {
  expect(narrowStores(all, "old").map((s) => s.name)).toEqual(["pv-shop-old_db"])
  expect(narrowStores(all, "sso").map((s) => s.name)).toEqual(["secret/shop/a"])
  expect(narrowStores(all, "postgres").map((s) => s.name)).toEqual(["shop_a"])
  expect(narrowStores(all, "  ").length).toBe(5)
})

test("deleteBlock: volumes of nobody or of stopped and removed previews", () => {
  const v = (o: Partial<Store>): Store => ({ id: "volume:x", name: "x", kind: "volume", removal: "deleted", ...o })
  expect(deleteBlock(v({ owner: undefined, removal: "none" }))).toBeNull()
  expect(deleteBlock(v({ owner: "docs-site/old", owner_down: true }))).toBeNull()
  expect(deleteBlock(v({ owner: "shop/cart" }), "stopped")).toBeNull()
  expect(deleteBlock(v({ owner: "shop/main" }), "running")).toBe("shop/main is running: stop it first")
  expect(deleteBlock(v({ owner: "shop/payments" }), "sleeping (waking)")).toContain("asleep")
  expect(deleteBlock(v({ owner: "shop/x" }), "partial (1/2 running)")).toBe("shop/x isn't stopped (partial (1/2 running)): stop it first")
  expect(deleteBlock(v({ owner: "shop/x" }))).toBe("Checking shop/x…")
  expect(deleteBlock(v({ kind: "postgres", provider: "shop/main", service: "pg" }))).toBe("It's kept inside pg on shop/main: drop it there")
})

test("deleteText names the volume, its size and that it can't be undone", () => {
  const one = deleteText([{ id: "volume:pv-a_db", name: "pv-a_db", kind: "volume", removal: "none", owner_gone: "pv-shop-a", size: 120_000_000 }])
  expect(one.title).toBe("Delete volume pv-a_db?")
  expect(one.body).toBe("pv-a_db (120 MB), left by pv-shop-a, a removed preview, is deleted from Docker with everything in it. This can't be undone.")
  const two = deleteText([
    { id: "volume:a", name: "a", kind: "volume", removal: "none", size: 1000 },
    { id: "volume:b", name: "b", kind: "volume", removal: "none" },
  ])
  expect(two.title).toBe("Delete 2 volumes?")
  expect(two.button).toBe("Delete 2 volumes")
  expect(two.body).toContain("(1.0 KB)")
})

test("dropCommand per kind", () => {
  const a = (kind: string, name: string) => dropCommand({ id: "", name, kind, removal: "kept" })
  expect(a("postgres", "shop_a")).toBe('DROP DATABASE "shop_a";')
  expect(a("mysql", "shop_a")).toBe("DROP DATABASE `shop_a`;")
  expect(a("vault", "secret/shop/a")).toBe("vault kv metadata delete 'secret/shop/a'")
  expect(a("redis", "3")).toBe("redis-cli -n 3 flushdb")
  expect(a("redis", "shop")).toBeNull()
  expect(a("postgres", 'a"b')).toBe('DROP DATABASE "a""b";')
  expect(a("mongo", 'a"b')).toBe('db.getSiblingDB("a\\"b").dropDatabase()')
  expect(a("postgres", "")).toBeNull()
  expect(a("volume", "x")).toBeNull()
})

test("orphansOf: the volumes a Doctor row stands for", () => {
  const all: Store[] = [
    { id: "volume:a", name: "a", kind: "volume", removal: "none", owner_gone: "pv-shop-old" },
    { id: "volume:b", name: "b", kind: "volume", removal: "none", owner_gone: "pv-shop-old" },
    { id: "volume:c", name: "c", kind: "volume", removal: "none" },
    { id: "volume:d", name: "d", kind: "volume", removal: "deleted", owner: "shop/main" },
  ]
  expect(orphansOf(all, "/data?q=pv-shop-old").map((s) => s.name)).toEqual(["a", "b"])
  expect(orphansOf(all, "/data?q=").map((s) => s.name)).toEqual(["c"])
  expect(orphansOf(all, undefined)).toEqual([])
})

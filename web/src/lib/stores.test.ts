import { expect, test } from "bun:test"
import { byOwner, byPlace, kindOf, narrowStores, orphanWhy, placeOf, removalWord, sizeText, storePath, totals, type Store } from "./stores"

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

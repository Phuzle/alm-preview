import { expect, test } from "bun:test"
import { byOwner, byPlace, narrowStores, placeOf, removalWord, sizeText, storePath, totals, type Store } from "./stores"

const st = (o: Partial<Store>): Store => ({ id: o.name ?? "x", name: "x", kind: "volume", owner: "shop/a", removal: "deleted", ...o })
const all = [
  st({ name: "pv-shop-a_db", size: 1000 }),
  st({ name: "shop_a", kind: "postgres", in: { provider: "shop/main", service: "pg" }, removal: "on_purge", size: 500 }),
  st({ name: "secret/shop/a", kind: "vault", in: { provider: "sso/main", service: "vault" }, removal: "kept" }),
  st({ name: "pv-shop-old_db", owner: "", owner_gone: "shop/old", removal: "kept", size: 2000 }),
  st({ name: "pv-docs-a", owner: "docs/a", size: 10 }),
]

test("byOwner puts nobody's first, then previews by name", () => {
  const g = byOwner(all)
  expect(g.map((x) => x.key)).toEqual(["", "docs/a", "shop/a"])
  expect(g[2].stores.map((s) => s.name)).toEqual(["pv-shop-a_db", "secret/shop/a", "shop_a"])
  expect(g[2].size).toBe(1500)
})

test("byPlace puts Docker first, then each shared service", () => {
  const g = byPlace(all)
  expect(g.map((x) => x.title)).toEqual(["Docker volumes", "pg · shop/main", "vault · sso/main"])
  expect(g[2].size).toBeUndefined() // no size known: "—", not 0 B
  expect(g[1].provider).toBe("shop/main")
})

test("words and numbers", () => {
  expect(placeOf(all[1])).toBe("pg on shop/main")
  expect(placeOf(all[0])).toBe("Docker")
  expect(all.map(removalWord)).toEqual(["Deleted with it", "on_purge drops it", "Kept", "Kept", "Deleted with it"])
  expect(sizeText(undefined)).toBe("—")
  expect(sizeText(1_400_000_000)).toBe("1.4 GB")
  expect(sizeText(340_000_000)).toBe("340 MB")
  expect(sizeText(512)).toBe("512 B")
  expect(storePath("postgres:shop/main:pg:shop_a")).toBe("/data/postgres%3Ashop%2Fmain%3Apg%3Ashop_a")
  expect(totals(all)).toEqual({ count: 5, size: 3510, orphans: 1, orphanSize: 2000 })
})

test("narrowStores matches name, owner, the gone owner and place", () => {
  expect(narrowStores(all, "old").map((s) => s.name)).toEqual(["pv-shop-old_db"])
  expect(narrowStores(all, "sso").map((s) => s.name)).toEqual(["secret/shop/a"])
  expect(narrowStores(all, "  ").length).toBe(5)
})

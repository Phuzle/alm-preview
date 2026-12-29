import { describe, expect, test } from "bun:test"
import type { SharedService, Snapshot } from "./api-types"
import { findItems, jumpItems } from "./jump"

const snap: Snapshot = {
  previews: [
    {
      id: "shop/checkout",
      project: "shop",
      dir: "/x",
      branch: "feat/checkout",
      state: "running",
      current: false,
      services_up: 2,
      services_total: 2,
      urls: { web: "https://checkout.shop.localhost", api: "https://api.checkout.shop.localhost" },
    },
    { id: "hello/main", project: "hello", dir: "/y", state: "sleeping", current: true, urls: null, services_up: 0, services_total: 2 },
  ],
  hosts: [
    { host: "checkout.shop.localhost", id: "shop/checkout", project: "shop", slug: "checkout", service: "web" },
    { host: "checkout.shop.localhost", id: "shop/checkout", project: "shop", slug: "checkout", service: "web" },
    { host: "kc.sso.localhost", id: "sso/main", project: "sso", slug: "main", service: "keycloak", shared: true },
    // A database: nothing a browser can open answers, so it isn't offered.
    { host: "db.checkout.shop.localhost", id: "shop/checkout", project: "shop", slug: "checkout", service: "db", no_http: true },
  ],
  routes: null,
}
const shared = [{ provider: "sso/main", service: "keycloak" }] as SharedService[]
const items = jumpItems(snap, shared, [{ action: "new", label: "New preview", words: "create up" }])

describe("jumpItems", () => {
  test("lists previews, their services, addresses (once each), shared services and actions", () => {
    expect(items.map((i) => i.key)).toEqual([
      "p:shop/checkout",
      "s:shop/checkout:api",
      "s:shop/checkout:web",
      "p:hello/main",
      "a:checkout.shop.localhost",
      "sh:sso/main:keycloak",
      "x:new",
    ])
  })
  test("a preview opens its page, an address its URL", () => {
    expect(items[0].to).toBe("/p/shop/checkout")
    expect(items.find((i) => i.kind === "address")?.href).toBe("https://checkout.shop.localhost")
  })
  test("works before anything has loaded", () => {
    expect(jumpItems(undefined, undefined, [])).toEqual([])
  })
})

describe("findItems", () => {
  test("every word must match, label matches first", () => {
    expect(findItems(items, "web checkout").map((i) => i.key)).toEqual(["s:shop/checkout:web", "a:checkout.shop.localhost"])
    expect(findItems(items, "checkout")[0].key).toBe("p:shop/checkout")
  })
  test("matches a branch and an action's extra words", () => {
    expect(findItems(items, "feat/").map((i) => i.key)).toEqual(["p:shop/checkout"])
    expect(findItems(items, "create").map((i) => i.key)).toEqual(["x:new"])
  })
  test("an empty query lists everything up to the limit, previews first", () => {
    expect(findItems(items, "", 2).map((i) => i.key)).toEqual(["p:shop/checkout", "p:hello/main"])
  })
  test("no match is empty", () => {
    expect(findItems(items, "zzz")).toEqual([])
  })
})

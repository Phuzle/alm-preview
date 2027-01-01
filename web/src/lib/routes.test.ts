import { expect, test } from "bun:test"
import { match } from "./routes"

test("routes", () => {
  expect(match("/")).toEqual({ page: "previews" })
  expect(match("/p/shop/checkout")).toEqual({ page: "preview", project: "shop", slug: "checkout", tab: "services" })
  expect(match("/p/shop/checkout/logs")).toEqual({ page: "preview", project: "shop", slug: "checkout", tab: "logs" })
  expect(match("/p/shop/checkout/data")).toMatchObject({ tab: "data" })
  expect(match("/p/shop/checkout/hooks")).toMatchObject({ tab: "hooks" })
  expect(match("/p/shop/checkout/services")).toMatchObject({ tab: "services" })
  expect(match("/p/shop/checkout/nope").page).toBe("notfound")
  expect(match("/p/shop/checkout/remove")).toEqual({ page: "remove", project: "shop", slug: "checkout" })
  expect(match("/settings")).toEqual({ page: "settings" })
  expect(match("/shared")).toEqual({ page: "shared" })
  expect(match("/overview")).toEqual({ page: "overview" })
  expect(match("/shared/sso/main/keycloak")).toEqual({ page: "sharedService", provider: "sso/main", service: "keycloak" })
  expect(match("/shared/sso/main").page).toBe("notfound")
  expect(match("/routing")).toEqual({ page: "routing" })
  expect(match("/data")).toEqual({ page: "data" })
  expect(match("/doctor")).toEqual({ page: "doctor" })
  expect(match("/data/postgres%3Ashop%2Fmain%3Apg%3Ashop_a")).toEqual({ page: "store", id: "postgres:shop/main:pg:shop_a" })
  expect(match("/p/a%20b/c")).toMatchObject({ project: "a b" })
  expect(match("/whatever").page).toBe("notfound")
})

import { expect, test } from "bun:test"
import type { Attachment, Share } from "./api-types"
import { confirmFor, providerOf, since, addressConfirm, usersOf, usesOf } from "./preview-page"

const share = (provider: string): Share => ({ provider, provider_service: "x", alias: "", port: 1, host: "", stub: "forwarder" })
const att = (consumer: string, hook_error?: string): Attachment => ({
  consumer,
  service: "s",
  provider: "p",
  provider_service: "s",
  alias: "",
  port: 1,
  host: "",
  stub: "forwarder",
  hook_error,
})

test("where services come from", () => {
  const st = { shares: { keycloak: share("sso/main"), vault: share("sso/main"), api: share("shop/main") } }
  expect(providerOf(st, "keycloak")).toBe("sso/main")
  expect(providerOf(st, "web")).toBe(null)
  expect(usesOf(st)).toEqual(["shop/main", "sso/main"])
  expect(usesOf({})).toEqual([])
})

test("affected previews are named once", () => {
  const users = usersOf({ consumers: [att("shop/a"), att("shop/a"), att("shop/b"), att("docs/x")] })
  expect(users).toEqual(["docs/x", "shop/a", "shop/b"])
  expect(confirmFor("stop", "sso/main", users)?.body).toBe("docs/x, shop/a and shop/b use its services and lose them until it runs again.")
  expect(confirmFor("restart", "sso/main", ["shop/a"])).toEqual({
    title: "Restart sso/main?",
    body: "shop/a uses its services and loses them until it is back.",
    button: "Restart",
  })
  expect(confirmFor("sleep", "hello/main", [])).toBe(null)
})

test("since", () => {
  const now = Date.parse("2026-12-29T12:00:00Z")
  expect(since("2026-12-29T10:00:00Z", now)).toBe("2 h")
  expect(since("2026-12-29T11:55:00Z", now)).toBe("5 min")
  expect(since("2026-12-26T12:00:00Z", now)).toBe("3 d")
  expect(since(undefined, now)).toBe("")
})

test("use this one says which address moves, and from where", () => {
  expect(addressConfirm({ id: "shop/b", project_host: "shop.localhost", project_holder: "shop/a" })).toEqual({
    title: "Point shop.localhost at shop/b?",
    body: "It moves from shop/a, which keeps running at its own address.",
    button: "Use this one",
  })
  expect(addressConfirm({ id: "shop/b", project_host: "shop.localhost" }).body).toBe("Nobody holds it now.")
  expect(addressConfirm({ id: "shop/b", project_host: "shop.localhost", project_stale: "shop/a" }).body).toBe("Nobody holds it now: shop/a's link is gone.")
  expect(addressConfirm({ id: "shop/a", project_host: "shop.localhost", project_stale: "shop/a" }).body).toBe(
    "Nobody holds it now: this preview's link is gone.",
  )
})

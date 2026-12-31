import { expect, test } from "bun:test"
import { removeText, serviceMenu } from "./service-actions"

const st = (state: string) => ({ state, shares: { keycloak: { provider: "sso/main", provider_service: "keycloak" } } as never })
const words = (items: ReturnType<typeof serviceMenu>) =>
  items.map((i) =>
    i.kind === "provider"
      ? `provider ${i.provider}/${i.service}`
      : i.kind === "share"
        ? `share${i.current ? ` instead of ${i.current.provider}` : ""}`
        : i.kind === "unshare"
          ? `unshare from ${i.provider}`
          : `${i.action}${i.disabledWhy ? ` (${i.disabledWhy})` : ""}`,
  )

test("serviceMenu: running, stopped, shared, asleep, down", () => {
  expect(words(serviceMenu(st("running"), { name: "api", state: "running" }))).toEqual(["restart", "stop", "share"])
  expect(words(serviceMenu(st("running"), { name: "old-db", state: "exited" }))).toEqual(["start", "remove", "share"])
  expect(words(serviceMenu(st("running"), { name: "keycloak", state: "running" }))).toEqual([
    "provider sso/main/keycloak",
    "unshare from sso/main",
    "share instead of sso/main",
  ])
  expect(words(serviceMenu(st("sleeping (waking)"), { name: "api", state: "exited" }))).toEqual([
    "start (It's asleep: wake it first)",
    "restart (It's asleep: wake it first)",
    "share",
  ])
  expect(words(serviceMenu(st("down (data kept)"), { name: "api", state: "" }))).toEqual([
    "start (It has no containers)",
    "restart (It has no containers)",
    "share",
  ])
  expect(words(serviceMenu(st("partial (1/2 running)"), { name: "web", state: "missing" }))).toEqual([
    "start (It has no container: bring the preview up)",
    "share",
  ])
})

test("removeText names the container and what stays", () => {
  const t = removeText("shop/checkout", { name: "old-db", container: "pv-shop-checkout-old-db-1" })
  expect(t.title).toBe("Remove old-db's container?")
  expect(t.body).toContain("pv-shop-checkout-old-db-1 is removed from shop/checkout")
  expect(t.body).toContain("volumes and images stay")
})

test("serviceMenu: a compose service outside the manifest can't be shared", () => {
  const s = { state: "running", shares: {}, network_only: [{ name: "init-db" }] } as never
  expect(words(serviceMenu(s, { name: "init-db", state: "exited" }))).not.toContain("share")
  expect(words(serviceMenu(s, { name: "api", state: "running" }))).toContain("share")
})

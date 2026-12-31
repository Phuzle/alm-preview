import { expect, test } from "bun:test"
import type { SharedService } from "./api-types"
import { shareChoices, shareCommand, shareText, unshareText } from "./share-actions"

const svc = (provider: string, service: string, o: Partial<SharedService> = {}): SharedService => ({
  provider,
  service,
  url: "",
  alias: `${service}.${provider.replace("/", "-")}`,
  port: 80,
  state: "running",
  provider_state: "running",
  asleep: false,
  users: [],
  wired: [],
  breaks: [],
  sleep_refused: "",
  ...o,
})

test("shareChoices: others' services that are up and awake, the same name when there is one", () => {
  const all = [
    svc("sso/main", "vault"),
    svc("sso/main", "keycloak"),
    svc("sso/old", "keycloak", { provider_state: "down (data kept)", alias: "" }),
    svc("sso/nap", "keycloak", { asleep: true }),
    svc("shop/checkout", "keycloak"),
    svc("auth/main", "keycloak"),
  ]
  expect(shareChoices(all, "shop/checkout", "keycloak").map((s) => `${s.provider}.${s.service}`)).toEqual(["auth/main.keycloak", "sso/main.keycloak"])
  expect(shareChoices(all, "shop/checkout", "keycloak", "sso/main.keycloak").map((s) => `${s.provider}.${s.service}`)).toEqual(["auth/main.keycloak"])
  // No same name offered: every other one.
  expect(shareChoices(all, "shop/checkout", "ldap").map((s) => `${s.provider}.${s.service}`)).toEqual([
    "auth/main.keycloak",
    "sso/main.keycloak",
    "sso/main.vault",
  ])
  expect(shareChoices(null, "x/y", "a")).toEqual([])
})

test("share and unshare confirms say what restarts", () => {
  expect(shareCommand("auth", "sso/main", "keycloak")).toBe("alm pv up --share auth=sso/main.keycloak")
  expect(shareCommand("keycloak", "sso/main", "keycloak")).toBe("alm pv up --share keycloak=sso/main")
  const s = shareText("shop/checkout", "keycloak", { provider: "sso/main", service: "keycloak" })
  expect(s.title).toBe("Use sso/main's keycloak in shop/checkout?")
  expect(s.body).toContain("shop/checkout comes up again")
  expect(s.body).toContain("so they restart")
  expect(s.body).toContain("Its own keycloak container is replaced")
  expect(shareText("shop/checkout", "keycloak", { provider: "auth/main", service: "keycloak" }, "sso/main").body).toContain("It stops using sso/main's")
  const u = unshareText("shop/checkout", "keycloak", "sso/main")
  expect(u.title).toBe("Run shop/checkout's own keycloak?")
  expect(u.command).toBe("alm pv up --unshare keycloak")
  expect(u.body).toContain("sso/main's on_detach runs")
})

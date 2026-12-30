import { expect, test } from "bun:test"
import type { SharedService } from "./api-types"
import { actions, andList, byProvider, confirmText, serviceLook, sharedServicePath, sharing, usersOnce, whatElse } from "./shared"

const svc = (o: Partial<SharedService> = {}): SharedService => ({
  provider: "sso/main",
  service: "keycloak",
  url: "https://keycloak.main.sso.localhost",
  alias: "keycloak.sso-main",
  port: 8080,
  state: "running, healthy",
  provider_state: "running",
  asleep: false,
  users: [
    { id: "shop/a", service: "keycloak", state: "running", stub: "forwarder", hook_error: "" },
    { id: "shop/old", service: "keycloak", state: "down (data kept)", stub: "forwarder", hook_error: "" },
  ],
  wired: [],
  breaks: [],
  sleep_refused: "",
  ...o,
})

test.each([
  ["running, healthy", "running", "Running"],
  ["running, unhealthy", "failing", "Unhealthy"],
  ["running, starting", "starting", "Starting"],
  ["exited", "stopped", "Stopped"],
  ["no container", "stopped", "No container"],
  ["not known", "unknown", "Not known"],
  ["", "unknown", "Not known"],
  ["down", "down", "Down"],
])("%s", (state, kind, word) => {
  const l = serviceLook({ state, asleep: false })
  expect(l.kind).toBe(kind as never)
  expect(l.word).toBe(word)
})

test("asleep wins", () => expect(serviceLook({ state: "exited", asleep: true }).word).toBe("Asleep"))

test("actions say why not", () => {
  expect(actions(svc({ sleep_refused: "previews use it" })).find((a) => a.action === "sleep")?.disabled).toBe("Can't sleep: previews use it")
  expect(actions(svc({ asleep: true })).map((a) => a.action)).toEqual(["wake"])
  expect(actions(svc({ state: "not known" }))[0].disabled).toBe("Its state is not known")
})

test("confirm names the previews, not removed ones", () => {
  const c = confirmText(svc(), "restart")
  expect(c.body).toContain("shop/a uses it")
  expect(c.body).not.toContain("shop/old")
  expect(c.button).toBe("Restart, affecting shop/a")
  expect(confirmText(svc({ users: [] }), "sleep").body).toContain("No preview uses it.")
  expect(confirmText(svc({ wired: ["shop/b"] }), "restart").body).toContain("shop/a and shop/b use it")
})

const user = (id: string, service: string, state = "running") => ({ id, service, state, stub: "forwarder", hook_error: "" })

test("byProvider groups and sorts", () => {
  const g = byProvider([
    svc({ provider: "sso/main", service: "vault" }),
    svc({ provider: "data/main", service: "pg" }),
    svc({ provider: "sso/main", service: "keycloak" }),
  ])
  expect(g.map((x) => x.provider)).toEqual(["data/main", "sso/main"])
  expect(g[1].services.map((s) => s.service)).toEqual(["keycloak", "vault"])
  expect(byProvider(null)).toEqual([])
})

test("whatElse names each preview once, with all it loses", () => {
  const list = [
    svc({ provider: "sso/main", service: "keycloak", users: [user("shop/a", "auth"), user("shop/b", "auth")] }),
    svc({ provider: "sso/main", service: "vault", users: [user("shop/a", "vault"), user("shop/old", "vault", "down (data kept)")], wired: ["docs/x"] }),
    svc({ provider: "sso/main", service: "mongo", users: [user("shop/a", "db")] }),
    svc({ provider: "sso/main", service: "pg", users: [user("shop/a", "pg")] }),
    svc({ provider: "other/main", service: "pg", users: [user("shop/z", "pg")] }),
  ]
  expect(whatElse(list, "sso/main")).toEqual([
    { id: "docs/x", loses: [], wired: true },
    { id: "shop/a", loses: ["keycloak", "mongo", "pg", "vault"], wired: false },
    { id: "shop/b", loses: ["keycloak"], wired: false },
  ])
})

test("usersOnce, sharedServicePath, andList", () => {
  expect(usersOnce(svc({ users: [user("shop/a", "x"), user("shop/a", "y"), user("docs/b", "x")] }))).toEqual(["docs/b", "shop/a"])
  expect(sharedServicePath("sso/main", "key cloak")).toBe("/shared/sso/main/key%20cloak")
  expect(andList(["a"])).toBe("a")
  expect(andList(["a", "b", "c"])).toBe("a, b and c")
})

test("sharing: providers used, each once; services provided", () => {
  const mk = (provider: string, service: string, users: string[]) =>
    ({ provider, service, users: users.map((id) => ({ id, service, state: "running", stub: "", hook_error: "" })) }) as unknown as SharedService
  const { uses, provides } = sharing([mk("sso/main", "keycloak", ["shop/a", "shop/b"]), mk("sso/main", "vault", ["shop/a"]), mk("data/main", "pg", ["shop/a"])])
  expect(uses.get("shop/a")).toEqual(["data/main", "sso/main"])
  expect(uses.get("shop/b")).toEqual(["sso/main"])
  expect(provides.get("sso/main")).toBe(2)
  expect(uses.get("sso/main")).toBeUndefined()
  expect(sharing(null).uses.size).toBe(0)
})

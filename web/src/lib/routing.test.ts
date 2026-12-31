import { expect, test } from "bun:test"
import type { HostInfo } from "./api-types"
import {
  fixedHosts,
  headerProblem,
  queryString,
  readQuery,
  resolvePath,
  ruleBody,
  ruleCommand,
  ruleHosts,
  ruleProblem,
  ruleSentence,
  whenText,
  type RuleForm,
} from "./routing"

test("whenText", () => {
  expect(whenText({ path: "/api" })).toBe("/api/*")
  expect(whenText({ header: { name: "X-Preview", value: "b" } })).toBe("X-Preview: b")
  expect(whenText({ path: "/a", cookie: { name: "p", value: "1" } })).toBe("/a/* · cookie p=1")
  expect(whenText({})).toBe("always")
})

test("fixedHosts keeps fixed addresses, not shared ones, by address", () => {
  const h = (host: string, o: Partial<HostInfo> = {}): HostInfo => ({ host, id: "a/b", project: "a", slug: "b", service: "web", ...o })
  const got = fixedHosts([
    h("z.localhost", { fixed: true }),
    h("x.b.a.localhost"),
    h("a.localhost", { fixed: true, current: true }),
    h("s.localhost", { fixed: true, shared: true }),
  ])
  expect(got.map((x) => x.host)).toEqual(["a.localhost", "z.localhost"])
  expect(fixedHosts(undefined)).toEqual([])
})

test("the query round-trips through the page URL", () => {
  const s = queryString(" shop.localhost/api ", "X-Preview: b")
  expect(s).toBe("?url=shop.localhost%2Fapi&header=X-Preview%3A+b")
  expect(readQuery(s)).toEqual({ url: "shop.localhost/api", header: "X-Preview: b" })
  expect(queryString("", "")).toBe("")
  expect(resolvePath("", "x")).toBeNull()
  expect(resolvePath("a.localhost", "")).toBe("/api/routes/resolve?url=a.localhost")
})

test("headerProblem", () => {
  expect(headerProblem("")).toBe("")
  expect(headerProblem("X-A: 1")).toBe("")
  expect(headerProblem("nocolon")).not.toBe("")
  expect(headerProblem(": 1")).not.toBe("")
})

const web: HostInfo = { host: "a.shop.localhost", id: "shop/a", project: "shop", slug: "a", service: "web", public: true }
const proj: HostInfo = { host: "shop.localhost", id: "shop/a", project: "shop", slug: "a", service: "web", current: true, fixed: true }
const form = (o: Partial<RuleForm>): RuleForm => ({ host: web, kind: "header", value: "X-Preview: b", to: "shop/b", toService: "", ...o })

test("ruleHosts: own HTTP addresses and project addresses, not shared ones", () => {
  const all: HostInfo[] = [web, proj, { ...web, host: "pg.shop-a", no_http: true }, { ...web, host: "kc.sso.localhost", shared: true }]
  expect(ruleHosts(all).map((h) => h.host)).toEqual(["a.shop.localhost", "shop.localhost"])
  expect(ruleHosts(null)).toEqual([])
})

test("ruleProblem says what's missing or malformed", () => {
  expect(ruleProblem(form({}))).toBe("")
  expect(ruleProblem(form({ host: null }))).toBe("Pick an address")
  expect(ruleProblem(form({ value: " " }))).toBe("Give a header")
  expect(ruleProblem(form({ value: "X-Preview" }))).toBe("Write it as NAME: VALUE")
  expect(ruleProblem(form({ kind: "cookie", value: "p=" }))).toBe("Write it as NAME=VALUE")
  expect(ruleProblem(form({ kind: "path", value: "api" }))).toBe("A path starts with /")
  expect(ruleProblem(form({ to: "" }))).toBe("Pick where requests go")
  expect(ruleProblem(form({ to: "shop/a" }))).toBe("That's where they go already")
  expect(ruleProblem(form({ to: "shop/a", toService: "api" }))).toBe("")
  expect(ruleProblem(form({ host: proj, to: "shop/a" }))).toBe("")
})

test("ruleBody, ruleCommand and ruleSentence say the same rule", () => {
  expect(ruleBody(form({}))).toEqual({ id: "shop/a", to: "shop/b", service: "web", header: "X-Preview: b" })
  expect(ruleBody(form({ host: proj, kind: "path", value: "/api", toService: "api" }))).toEqual({ id: "shop/a", to: "shop/b.api", current: true, path: "/api" })
  expect(ruleCommand(form({}))).toBe("alm pv route shop/a --to shop/b --header 'X-Preview: b' --service web")
  expect(ruleCommand(form({ host: proj, kind: "cookie", value: "p=b" }))).toBe("alm pv route shop/a --to shop/b --cookie p=b --current")
  expect(ruleCommand(form({ value: "X: it's" }))).toBe("alm pv route shop/a --to shop/b --header 'X: it'\\''s' --service web")
  expect(ruleSentence(form({}))).toBe("Requests to a.shop.localhost with the header X-Preview: b go to shop/b.")
  expect(ruleSentence(form({ host: proj, kind: "path", value: "/api", toService: "api" }))).toBe("Requests to shop.localhost under /api go to shop/b's api.")
})

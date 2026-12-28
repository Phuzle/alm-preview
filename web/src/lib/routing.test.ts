import { expect, test } from "bun:test"
import type { HostInfo } from "./api-types"
import { fixedHosts, headerProblem, queryString, readQuery, resolvePath, whenText } from "./routing"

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

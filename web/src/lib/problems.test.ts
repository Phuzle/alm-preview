import { expect, test } from "bun:test"
import type { DoctorReport, Finding, Row, Snapshot } from "./api-types"
import { anyBroken, problemCount, problems, whatOf } from "./problems"

const f = (cause: string, status: string, action: string, touches: Finding["previews"]): Finding => ({
  cause,
  title: cause,
  status,
  why: "",
  fix: "",
  action,
  previews: touches,
})
const row = (id: string, state: string, trouble?: string): Row => ({
  id,
  project: id.split("/")[0],
  dir: "",
  state,
  current: false,
  urls: null,
  services_up: 0,
  services_total: 0,
  trouble,
})

const doctor: DoctorReport = {
  checked: "",
  machine: [
    { name: "docker", status: "ok", detail: "" },
    { name: "docker compose", status: "warn", detail: "2.23.0: too old" },
  ],
  findings: [
    // A hook failed on a broken preview with no run to repeat, and its port is taken: one object, two findings.
    f("hook-failed", "fail", "rerun", [{ id: "shop/cart", detail: "on_create: exit 1" }]),
    f("port-taken", "fail", "start", [{ id: "shop/cart", detail: "bind failed" }]),
    f("folder-gone", "warn", "gc", [
      { id: "docs/old", detail: "folder is gone" },
      { id: "shop/cart", detail: "branch cart is gone" },
    ]),
    f("orphan-data", "warn", "data", [{ id: "pv-shop-x", detail: "1 volume · 1 GB", gone: true }]),
  ],
}
const snap: Snapshot = {
  previews: [row("shop/cart", "failed"), row("billing/main", "unhealthy (1)", "orders unhealthy"), row("docs/main", "running")],
  hosts: null,
  routes: null,
}

test("one entry per object, worst first, the fixable finding kept", () => {
  const ps = problems(snap, doctor)
  expect(ps.map((p) => [p.name, p.tone, p.more])).toEqual([
    ["billing/main", "bad", 0],
    ["shop/cart", "bad", 2],
    ["docker compose", "warn", 0],
    ["docs/old", "warn", 0],
    ["pv-shop-x", "warn", 0],
  ])
  const cart = ps.find((p) => p.name === "shop/cart")!
  expect(cart.finding?.cause).toBe("port-taken") // Start fixes it; the hook has no run to repeat
  expect(ps.find((p) => p.name === "billing/main")?.what).toBe("Orders unhealthy")
  expect(ps.find((p) => p.name === "pv-shop-x")?.gone).toBe(true)
})

test("the count is the number of objects, and nothing means zero", () => {
  expect(problemCount(snap, doctor)).toBe(5)
  expect(problemCount(undefined, undefined)).toBe(0)
  expect(anyBroken(problems(undefined, { checked: "", machine: null, findings: [f("untrusted", "warn", "trust", [{ id: "a/b", detail: "" }])] }))).toBe(false)
})

test("whatOf names the cause once", () => {
  expect(whatOf({ cause: "untrusted", title: "Manifest changed since it was approved" }, "its manifest changed since it was approved")).toBe(
    "Manifest changed since it was approved",
  )
  expect(whatOf({ cause: "folder-gone", title: "" }, "branch x is gone")).toBe("Branch x is gone")
  expect(whatOf({ cause: "leftovers", title: "" }, "2 containers")).toBe("Leftover: 2 containers")
  expect(whatOf({ cause: "leftovers", title: "" }, "1 leftover container: db")).toBe("1 leftover container: db")
})

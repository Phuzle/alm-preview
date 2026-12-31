import { describe, expect, test } from "bun:test"
import type { HostInfo, Row, RuleRow, Snapshot } from "@/lib/api-types"
import {
  cardPreview,
  backendNote,
  backendsFor,
  control,
  filterBackends,
  findHost,
  formatCode,
  headerFor,
  others,
  previewPage,
  shortList,
  tabFix,
  type TabHeader,
} from "./logic"

const row = (id: string, state: string, branch = ""): Row => ({
  id,
  project: id.split("/")[0],
  dir: "/x",
  state,
  current: false,
  urls: {},
  branch,
  services_up: 0,
  services_total: 0,
})
const host = (id: string, service = "web"): HostInfo => {
  const [project, slug] = id.split("/")
  return { host: `${slug}.${project}.localhost`, id, project, slug, service, public: true }
}
const rule = (on: string, target: string, value: string): RuleRow => ({
  id: `r-${value}`,
  host: on,
  host_of: "x",
  header: { name: "X-Preview", value },
  target,
  target_service: "web",
  added: "",
  project: "shop",
  live: true,
})
const snap = (previews: Row[], routes: RuleRow[] = []): Snapshot => ({ previews, hosts: previews.map((p) => host(p.id)), routes })
const header = (value: string, target: string): TabHeader => ({ host: "checkout.shop.localhost", name: "x-preview", value, target, ruleId: 1 })

describe("backendsFor", () => {
  const s = snap(
    [
      row("shop/checkout", "running"),
      row("shop/payments", "sleeping"),
      row("shop/main", "running"),
      row("shop/old", "down (data kept)"),
      row("docs/main", "running"),
    ],
    [rule("checkout.shop.localhost", "shop/payments", "payments")],
  )
  const info = host("shop/checkout")

  test("own first, then rules, then the project's others (running first); removed and other projects left out", () => {
    expect(backendsFor(s, info, undefined).map((b) => b.label)).toEqual(["its own", "payments", "main"])
  })
  test("the own backend is on without a header", () => {
    const bs = backendsFor(s, info, undefined)
    expect(bs.filter((b) => b.on).map((b) => b.id)).toEqual(["shop/checkout"])
  })
  test("the header's rule is on (header names match in any case)", () => {
    const bs = backendsFor(s, info, header("payments", "shop/payments"))
    expect(bs.filter((b) => b.on).map((b) => b.id)).toEqual(["shop/payments"])
  })
  test("a header whose rule is gone leaves its own on", () => {
    const bs = backendsFor(s, info, header("gone", "shop/gone"))
    expect(bs.find((b) => b.on)?.own).toBe(true)
  })
  test("headerFor reuses a rule's header or makes X-Preview: slug", () => {
    const bs = backendsFor(s, info, undefined)
    expect(headerFor(bs[1])).toEqual({ name: "X-Preview", value: "payments" })
    expect(headerFor(bs[2])).toEqual({ name: "X-Preview", value: "main" })
  })
})

describe("control", () => {
  test("segmented up to 3, a list from the 4th", () => {
    expect(control(1)).toBe("none")
    expect(control(2)).toBe("segmented")
    expect(control(3)).toBe("segmented")
    expect(control(4)).toBe("list")
  })
  test("search keeps the chosen one", () => {
    const s = snap(["checkout", "a1", "a2", "b1"].map((x) => row(`shop/${x}`, "running")))
    const bs = backendsFor(s, host("shop/checkout"), undefined)
    expect(filterBackends(bs, "a").map((b) => b.label)).toEqual(["its own", "a1", "a2"])
    expect(filterBackends(bs, " ").length).toBe(4)
  })
})

describe("backendNote", () => {
  const s = snap([row("shop/checkout", "running"), row("shop/payments", "sleeping")])
  const [own, payments] = backendsFor(s, host("shop/checkout"), undefined)
  test("sleeping says it wakes, with the time when known", () => {
    expect(backendNote(payments, "checkout", 3.4)).toBe("payments is asleep: picking it wakes it, about 3 s. Only this tab.")
    expect(backendNote(payments, "checkout", undefined)).toBe("payments is asleep: picking it wakes it. Only this tab.")
  })
  test("own", () => expect(backendNote(own, "checkout", undefined)).toBe("Uses checkout's own backend."))
})

describe("shortList", () => {
  const s = snap([
    row("docs/main", "unhealthy (1)"),
    row("shop/main", "running"),
    row("shop/payments", "sleeping"),
    row("shop/search", "failed"),
    row("shop/checkout", "running", "feat/checkout"),
    row("blog/a", "stopped"),
    row("blog/b", "running"),
    row("blog/c", "sleeping (waking)"),
  ])
  test("this tab's project first, failing first, then by name; at most 6", () => {
    const { rows, total } = shortList(s, "shop", "shop/checkout")
    expect(total).toBe(8)
    expect(rows.map((r) => r.row.id)).toEqual(["shop/search", "shop/checkout", "shop/main", "shop/payments", "docs/main", "blog/c"])
  })
  test("without a tab, failing first across projects", () => {
    expect(
      shortList(s, undefined, undefined)
        .rows.map((r) => r.row.id)
        .slice(0, 2),
    ).toEqual(["docs/main", "shop/search"])
  })
  test("each project's rows stay together, so its heading shows once", () => {
    const projects = shortList(s, undefined, undefined, 10).rows.map((r) => r.row.project)
    expect(projects.filter((p, i) => i === 0 || projects[i - 1] !== p)).toEqual(["docs", "shop", "blog"])
  })
  test("a word for every state but running; one action each", () => {
    const { rows } = shortList(s, "shop", "shop/checkout", 10)
    const by = Object.fromEntries(rows.map((r) => [r.row.id, r]))
    expect(by["shop/main"].sub).toBe("")
    expect(by["shop/checkout"].sub).toBe("this tab · feat/checkout")
    expect(by["shop/payments"].sub).toBe("Asleep")
    expect(by["docs/main"].sub).toBe("unhealthy (1)")
    expect(by["shop/payments"].action).toBe("wake")
    expect(by["shop/main"].action).toBe("sleep")
    expect(by["blog/a"].action).toBe("start")
    expect(by["blog/c"].sub).toBe("Waking")
    expect(by["blog/c"].action).toBeUndefined()
  })
})

describe("tabFix and others", () => {
  test("cardPreview: the picked backend, or its own when the header is stale", () => {
    const s = snap([row("shop/checkout", "running"), row("shop/main", "running")])
    const info = findHost(s, "https://checkout.shop.localhost/")!
    expect(cardPreview(s, info, undefined)).toBe("shop/checkout")
    const stale = { host: info.host, name: "X-Preview", value: "gone", target: "shop/main", ruleId: 9 }
    expect(cardPreview(s, info, stale)).toBe("shop/checkout")
    expect(cardPreview(s, undefined, undefined)).toBeUndefined()
  })
  test("the tab's one fix: Wake, Start, Restart, or none", () => {
    expect(tabFix("asleep")).toBe("wake")
    expect(tabFix("stopped")).toBe("start")
    expect(tabFix("failing")).toBe("restart")
    expect(tabFix("running")).toBeUndefined()
    expect(tabFix("starting")).toBeUndefined()
  })
  test("others leaves out this tab's preview and keeps at most four", () => {
    const s = snap([
      row("shop/checkout", "running"),
      row("shop/a", "running"),
      row("shop/b", "failed"),
      row("shop/c", "sleeping"),
      row("docs/x", "running"),
      row("docs/y", "stopped"),
    ])
    const o = others(s, "shop", "shop/checkout")
    expect(o.total).toBe(6)
    expect(o.rows.map((r) => r.row.id)).toEqual(["shop/b", "shop/a", "shop/c", "docs/x"])
    expect(o.rows[0].action).toBe("restart")
  })
})

test("findHost ignores the dashboard and non-web URLs", () => {
  const s = snap([row("shop/checkout", "running")])
  expect(findHost(s, "https://checkout.shop.localhost/cart")?.id).toBe("shop/checkout")
  expect(findHost(s, "https://preview.localhost/")).toBeUndefined()
  expect(findHost(s, "chrome://extensions")).toBeUndefined()
})

test("previewPage", () => {
  expect(previewPage("shop/checkout")).toBe("/p/shop/checkout")
  expect(previewPage("shop/a b", "logs")).toBe("/p/shop/a%20b/logs")
})

test("formatCode", () => {
  expect(formatCode("k7q4")).toBe("K7Q4")
  expect(formatCode("k7q49wxz")).toBe("K7Q4-9WXZ")
  expect(formatCode("K7Q4-9WXZ-extra")).toBe("K7Q4-9WXZ")
  expect(formatCode(" k7 q4 9w ")).toBe("K7Q4-9W")
})

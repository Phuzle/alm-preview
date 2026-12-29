import { expect, test } from "bun:test"
import type { Row } from "./api-types"
import { formatBytes, groupPreviews, memBytes, tildify, totalMemory } from "./group"

const row = (id: string, state: string, extra: Partial<Row> = {}): Row => ({
  id,
  project: id.split("/")[0],
  dir: `/Users/me/code/${id}`,
  state,
  current: false,
  services_up: 0,
  services_total: 0,
  urls: { web: `https://${id.split("/")[1]}.${id.split("/")[0]}.localhost` },
  ...extra,
})

const rows = [
  row("docs/main", "running"),
  row("shop/main", "running", { current: true }),
  row("shop/search", "unhealthy (1)"),
  row("shop/pay", "sleeping", { branch: "feat/pay" }),
]

test("trouble first, then by name; projects with trouble first", () => {
  const g = groupPreviews(rows, { filter: "all", q: "", unknown: false })
  expect(g.map((x) => x.project)).toEqual(["shop", "docs"])
  expect(g[0].cards.map((c) => c.slug)).toEqual(["search", "main", "pay"])
  const two = groupPreviews([row("a/zed", "running"), row("a/alpha", "sleeping"), row("a/mid", "failed")], { filter: "all", q: "", unknown: false })
  expect(two[0].cards.map((c) => c.slug)).toEqual(["mid", "alpha", "zed"])
})

test("broken shows only failing previews", () => {
  expect(groupPreviews(rows, { filter: "broken", q: "", unknown: false }).flatMap((g) => g.cards.map((c) => c.slug))).toEqual(["search"])
})

test("memory: parse, format, total", () => {
  expect(memBytes("398MiB")).toBe(398 * 1024 ** 2)
  expect(memBytes("1.5 GiB")).toBe(1.5 * 1024 ** 3)
  expect(memBytes("")).toBe(null)
  expect(memBytes("0B")).toBe(0)
  expect(formatBytes(22 * 1024 ** 2)).toBe("22 MiB")
  expect(formatBytes(8.7 * 1024 ** 3)).toBe("8.7 GiB")
  expect(totalMemory([row("a/b", "running", { memory: "512MiB" }), row("a/c", "running", { memory: "1GiB" }), row("a/d", "sleeping")])).toBe("1.5 GiB")
  expect(totalMemory([row("a/b", "running")])).toBe("")
})

test("filter and search", () => {
  expect(groupPreviews(rows, { filter: "asleep", q: "", unknown: false })[0].cards.map((c) => c.slug)).toEqual(["pay"])
  expect(groupPreviews(rows, { filter: "all", q: "FEAT/PAY", unknown: false }).flatMap((g) => g.cards).length).toBe(1)
})

test("unknown when the list couldn't be read", () => {
  const g = groupPreviews(rows, { filter: "all", q: "", unknown: true })
  expect(g.flatMap((x) => x.cards).every((c) => c.look.word === "Not known")).toBe(true)
})

test("tildify", () => expect(tildify("/Users/me/code/shop")).toBe("~/code/shop"))

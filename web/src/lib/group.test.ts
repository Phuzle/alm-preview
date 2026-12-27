import { expect, test } from "bun:test"
import type { Row } from "./api-types"
import { groupPreviews, tildify } from "./group"

const row = (id: string, state: string, extra: Partial<Row> = {}): Row => ({
  id,
  project: id.split("/")[0],
  dir: `/Users/me/code/${id}`,
  state,
  current: false,
  urls: { web: `https://${id.split("/")[1]}.${id.split("/")[0]}.localhost` },
  ...extra,
})

const rows = [
  row("docs/main", "running"),
  row("shop/main", "running", { current: true }),
  row("shop/search", "unhealthy (1)"),
  row("shop/pay", "sleeping", { branch: "feat/pay" }),
]

test("failing first, projects with failures first", () => {
  const g = groupPreviews(rows, { filter: "all", q: "", unknown: false })
  expect(g.map((x) => x.project)).toEqual(["shop", "docs"])
  expect(g[0].cards.map((c) => c.slug)).toEqual(["search", "main", "pay"])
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

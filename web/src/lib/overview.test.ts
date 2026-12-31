import { expect, test } from "bun:test"
import type { Activity, Row, SharedService } from "./api-types"
import { memBytes, memText, projects, recent, totalMemory } from "./overview"

const row = (id: string, state: string, memory?: string): Row => ({
  id,
  project: id.split("/")[0],
  dir: "",
  state,
  current: false,
  urls: null,
  services_up: 0,
  services_total: 0,
  memory,
})

test("memory words in bytes and back", () => {
  expect(memBytes("398MiB")).toBe(398 * 1024 ** 2)
  expect(memBytes("1.5GiB")).toBe(1.5 * 1024 ** 3)
  expect(memBytes("12KB")).toBe(12 * 1024)
  expect(memBytes(undefined)).toBe(0)
  expect(memBytes("n/a")).toBe(0)
  expect(memText(2.1 * 1024 ** 3)).toBe("2.1 GB")
  expect(memText(412 * 1024 ** 2)).toBe("412 MB")
})

test("projects: trouble first, previews sorted, memory and shares summed", () => {
  const rows = [row("shop/main", "running", "400MiB"), row("shop/cart", "failed"), row("docs/main", "running", "100MiB"), row("sso/main", "sleeping")]
  const shared = [{ provider: "sso/main" }, { provider: "sso/main" }, { provider: "shop/main" }] as SharedService[]
  const ps = projects(rows, shared)
  expect(ps.map((p) => [p.project, p.worst, p.provides])).toEqual([
    ["shop", "failing", 1],
    ["docs", "running", 0],
    ["sso", "asleep", 2],
  ])
  expect(ps[0].previews.map((r) => r.id)).toEqual(["shop/cart", "shop/main"])
  expect(ps[0].memory).toBe(400 * 1024 ** 2)
  expect(totalMemory(rows)).toBe(500 * 1024 ** 2)
})

test("recent: newest first, at most n", () => {
  const a = (id: string, started: string) => ({ id, started }) as Activity
  expect(recent([a("1", "2026-01-01T10:00:00Z"), a("2", "2026-01-01T12:00:00Z"), a("3", "2026-01-01T11:00:00Z")], 2).map((x) => x.id)).toEqual(["2", "3"])
  expect(recent(null)).toEqual([])
})

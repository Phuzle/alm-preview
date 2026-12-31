import { expect, test } from "bun:test"
import type { HookRun } from "./api-types"
import { batchOf, batchResult, batches, durationText, ownerWhy, rerunTitle, rerunWhy, resultOf, runPath, runsByHook, whenItRuns } from "./hook-runs"

const run = (o: Partial<HookRun>): HookRun => ({ id: "x", hook: "on_attach", started: "2026-12-29T09:00:00.000Z", duration_ms: 100, exit: 0, ...o })

test("runsByHook: manifest order, newest first, gone hooks last", () => {
  const got = runsByHook(
    [
      { name: "on_create", run: "./seed.sh" },
      { name: "on_attach", run: "./register.sh" },
      { name: "on_purge", run: "./drop.sh" },
    ],
    [
      run({ id: "a1", started: "2026-12-29T09:00:00.000Z" }),
      run({ id: "c1", hook: "on_create" }),
      run({ id: "a2", started: "2026-12-29T10:00:00.000Z" }),
      run({ id: "d1", hook: "on_detach" }),
    ],
  )
  expect(got.map((g) => [g.hook, g.runs.map((r) => r.id)])).toEqual([
    ["on_create", ["c1"]],
    ["on_attach", ["a2", "a1"]],
    ["on_purge", []],
    ["on_detach", ["d1"]],
  ])
  expect(got[3].run).toBeUndefined()
  expect(runsByHook(undefined, undefined)).toEqual([])
})

test("resultOf", () => {
  expect(resultOf({ exit: 0 })).toEqual({ tone: "ok", word: "Done" })
  expect(resultOf({ exit: 3, error: "exit status 3" })).toEqual({ tone: "bad", word: "Exit 3" })
  expect(resultOf({ exit: -1, error: "ran out of time after 5m0s" })).toEqual({ tone: "bad", word: "Timed out" })
  expect(resultOf({ exit: -1, error: "not trusted" })).toEqual({ tone: "bad", word: "Didn't run" })
})

test("durationText", () => {
  expect(durationText(120)).toBe("120 ms")
  expect(durationText(1234)).toBe("1.2 s")
  expect(durationText(48_000)).toBe("48 s")
  expect(durationText(125_000)).toBe("2 min 5 s")
  expect(durationText(120_000)).toBe("2 min")
})

test("runPath", () => {
  expect(runPath("sso/main", "abc")).toBe("/p/sso/main/hooks?run=abc")
})

test("whenItRuns says something for each hook", () => {
  for (const h of ["on_create", "on_attach", "on_detach", "on_purge"]) expect(whenItRuns(h)).not.toBe("")
  expect(whenItRuns("other")).toBe("")
})

test("batches: one attach of six services is one row naming the consumer once", () => {
  const six = ["vault", "search", "postgres", "mongo", "keycloak", "clickhouse"]
  const at = (min: number, sec: number) => `2026-12-31T09:${String(min).padStart(2, "0")}:${String(sec).padStart(2, "0")}.000Z`
  // Newest first: two attaches an hour apart, then a run for another consumer.
  const runs = [
    ...six.map((s, i) => run({ id: `b${i}`, for: "shop/checkout", service: s, started: at(59, 10 - i) })),
    ...six.map((s, i) => run({ id: `a${i}`, for: "shop/checkout", service: s, started: at(0, 10 - i), exit: s === "keycloak" ? 22 : 0 })),
    run({ id: "c", for: "docs-site/main", service: "postgres", started: at(0, 1) }),
  ]
  const bs = batches(runs)
  expect(bs.map((b) => [b.for, b.runs.length])).toEqual([
    ["shop/checkout", 6],
    ["shop/checkout", 6],
    ["docs-site/main", 1],
  ])
  expect(batchResult(bs[0])).toEqual({ tone: "ok", word: "Done" })
  expect(batchResult(bs[1])).toEqual({ tone: "bad", word: "1 failed" })
  expect(batchResult(bs[2])).toEqual({ tone: "ok", word: "Done" })
  expect(batchOf(bs, "a4")?.id).toBe("a0")
  expect(batchOf(bs, null)).toBeUndefined()
})

test("batches: a service again, another consumer, or a run without one start a new row", () => {
  const bs = batches([
    run({ id: "1", for: "shop/a", service: "pg", started: "2026-12-31T09:00:05.000Z" }),
    run({ id: "2", for: "shop/a", service: "pg", started: "2026-12-31T09:00:04.000Z" }),
    run({ id: "3", for: "shop/b", service: "pg", started: "2026-12-31T09:00:03.000Z" }),
    run({ id: "4", hook: "on_create", started: "2026-12-31T09:00:02.000Z" }),
    run({ id: "5", hook: "on_create", started: "2026-12-31T09:00:01.000Z" }),
  ])
  expect(bs.map((b) => b.runs.map((r) => r.id))).toEqual([["1"], ["2"], ["3"], ["4"], ["5"]])
  expect(batchResult(bs[0])).toEqual(resultOf(bs[0].runs[0]))
})

test("rerunWhy: on_create and on_attach that failed can run again", () => {
  expect(rerunWhy({ hook: "on_create", exit: 1 })).toBe("")
  expect(rerunWhy({ hook: "on_attach", exit: -1, error: "ran out of time after 5m0s" })).toBe("")
  expect(rerunWhy({ hook: "on_attach", exit: 0 })).toBe("It worked")
  expect(rerunWhy({ hook: "on_detach", exit: 1 })).toContain("not again from here")
  expect(rerunWhy({ hook: "on_purge", exit: 2 })).toContain("not again from here")
})

test("rerunTitle names the hook as the service does", () => {
  expect(rerunTitle("shop/a", { hook: "on_create" })).toBe("on_create of shop/a")
  expect(rerunTitle("sso/main", { hook: "on_attach", for: "shop/a", service: "keycloak" })).toBe("on_attach of keycloak for shop/a")
})

test("ownerWhy: hooks run again only on a preview that is up", () => {
  expect(ownerWhy("a/b", "running")).toBe("")
  expect(ownerWhy("a/b", "unhealthy (1)")).toBe("")
  expect(ownerWhy("a/b", "failed")).toBe("a/b isn't up (failed): its hooks run again on its next up")
  expect(ownerWhy("a/b", "sleeping")).toContain("isn't up")
  expect(ownerWhy("a/b", "starting")).toContain("isn't up")
})

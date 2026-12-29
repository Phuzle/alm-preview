import { expect, test } from "bun:test"
import type { HookRun } from "./api-types"
import { durationText, resultOf, runPath, runsByHook, whenItRuns } from "./hook-runs"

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

import { describe, expect, test } from "bun:test"
import { pillFor } from "./pill"

describe("pillFor", () => {
  test.each([
    ["running", "ok", "Running"],
    ["running, healthy", "ok", "Healthy"],
    ["healthy", "ok", "Healthy"],
    ["sleeping", "idle", "Asleep"],
    ["stopped", "idle", "Stopped"],
    ["down (data kept)", "idle", "Down"],
    ["starting", "warn", "Starting"],
    ["sleeping (waking)", "warn", "Waking"],
    ["partial (2/3 running)", "warn", "Partial"],
    ["running, starting", "warn", "Starting"],
    ["failed, running", "bad", "Broken"],
    ["unhealthy (1)", "bad", "Unhealthy"],
    ["running, unhealthy", "bad", "Unhealthy"],
    ["missing", "bad", "Missing"],
    ["no container", "bad", "Missing"],
    ["not known", "idle", "Not known"],
    ["", "idle", "Not known"],
  ])("%p is %p %p", (state, tone, word) => {
    const p = pillFor(state)
    expect(p.tone).toBe(tone as never)
    expect(p.word).toBe(word)
  })

  test("keeps the API's words when they say more", () => {
    expect(pillFor("partial (2/3 running)").detail).toBe("partial (2/3 running)")
    expect(pillFor("running").detail).toBe("")
  })

  test("an unknown word shows as it is, grey", () => {
    expect(pillFor("paused")).toEqual({ tone: "idle", word: "Paused", detail: "" })
  })
})

test("a finished one-shot job reads Done, green (T-20)", () => {
  expect(pillFor("done")).toEqual({ tone: "ok", word: "Done", detail: "" })
})

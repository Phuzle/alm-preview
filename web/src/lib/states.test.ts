import { expect, test } from "bun:test"
import { classify, matchesFilter, parseFilter } from "./states"

test.each([
  ["running", "running", "Running"],
  ["failed, running", "failing", "Failing"],
  ["unhealthy (1)", "failing", "Failing"],
  ["partial (1/3 running)", "failing", "Failing"],
  ["starting", "starting", "Starting"],
  ["sleeping", "asleep", "Asleep"],
  ["sleeping (waking)", "starting", "Waking"],
  ["stopped", "stopped", "Stopped"],
  ["down (data kept)", "down", "Down"],
  ["", "unknown", "Not known"],
  ["not known", "unknown", "Not known"],
])("%s", (state, kind, word) => {
  const l = classify(state)
  expect(l.kind).toBe(kind as never)
  expect(l.word).toBe(word)
})

test("parseFilter", () => {
  expect(parseFilter("broken")).toBe("broken")
  expect(parseFilter("failing")).toBe("broken")
  expect(parseFilter("stopped")).toBe("all")
  expect(parseFilter(null)).toBe("all")
})

test("filters", () => {
  expect(matchesFilter("starting", "running")).toBe(true)
  expect(matchesFilter("failing", "broken")).toBe(true)
  expect(matchesFilter("stopped", "broken")).toBe(false)
  expect(matchesFilter("failing", "asleep")).toBe(false)
})

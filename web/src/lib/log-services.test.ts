import { expect, test } from "bun:test"
import { choose, narrow, serviceRows, showServiceColumn, step, svcWord } from "./log-services"

test("svcWord prefers health while running", () => {
  expect(svcWord({ state: "running", health: "unhealthy" })).toBe("unhealthy")
  expect(svcWord({ state: "running", health: "none" })).toBe("running")
  expect(svcWord({ state: "exited", health: "healthy" })).toBe("exited")
  expect(svcWord({})).toBe("")
})

test("serviceRows: trouble first, then by name; unknown services have no word", () => {
  const rows = serviceRows(
    [
      { name: "web", state: "running" },
      { name: "api", state: "running", health: "unhealthy" },
      { name: "cache", state: "running", health: "healthy" },
      { name: "worker", state: "starting" },
      { name: "db" },
      { name: "admin", state: "exited" },
    ],
    { api: 3 },
    true,
  )
  expect(rows.map((r) => r.name)).toEqual(["api", "worker", "admin", "cache", "db", "web"])
  expect(rows[0]).toEqual({ name: "api", tone: "bad", word: "Unhealthy", trouble: true, errors: 3 })
  expect(rows[1].tone).toBe("warn")
  // in a resting preview a stopped service isn't trouble
  expect(rows.find((r) => r.name === "admin")).toMatchObject({ trouble: false, word: "Stopped" })
  expect(rows.find((r) => r.name === "db")).toMatchObject({ trouble: false, word: "", tone: "idle", errors: 0 })
})

test("serviceRows: an exited service is trouble while its preview runs", () => {
  const running = serviceRows(
    [
      { name: "web", state: "running" },
      { name: "worker", state: "exited" },
    ],
    {},
  )
  expect(running[0]).toMatchObject({ name: "worker", trouble: true, tone: "bad", word: "Exited" })
  const asleep = serviceRows(
    [
      { name: "web", state: "exited" },
      { name: "api", state: "exited" },
    ],
    {},
    true,
  )
  expect(asleep.map((r) => [r.name, r.trouble, r.word])).toEqual([
    ["api", false, "Stopped"],
    ["web", false, "Stopped"],
  ])
})

test("serviceRows: a missing container is trouble", () => {
  expect(serviceRows([{ name: "web", state: "missing" }], {})[0].trouble).toBe(true)
})

test("narrow ignores case and spaces", () => {
  const rows = serviceRows([{ name: "Worker-1" }, { name: "worker-2" }, { name: "web" }], {})
  expect(narrow(rows, " WORK ").map((r) => r.name)).toEqual(["Worker-1", "worker-2"])
  expect(narrow(rows, "").length).toBe(3)
})

test("choose: a click selects one, Cmd/Ctrl toggles, all of them is all", () => {
  expect(choose(["a", "b"], "c", false, 4)).toEqual(["c"])
  expect(choose([], "a", true, 4)).toEqual(["a"])
  expect(choose(["a"], "b", true, 4)).toEqual(["a", "b"])
  expect(choose(["a", "b"], "a", true, 4)).toEqual(["b"])
  expect(choose(["a", "b", "c"], "d", true, 4)).toEqual([])
  expect(choose(["a"], null, false, 4)).toEqual([])
})

test("step goes round through all", () => {
  const order = ["api", "db", "web"]
  expect(step(order, [], 1)).toBe("api")
  expect(step(order, [], -1)).toBe("web")
  expect(step(order, ["api"], 1)).toBe("db")
  expect(step(order, ["web"], 1)).toBe(null)
  expect(step(order, ["api"], -1)).toBe(null)
  // several selected: start from all
  expect(step(order, ["api", "web"], 1)).toBe("api")
  // a selected service the list doesn't have (filtered out): start from all
  expect(step(order, ["gone"], 1)).toBe("api")
})

test("showServiceColumn only when more than one can show", () => {
  expect(showServiceColumn([], 3)).toBe(true)
  expect(showServiceColumn(["a", "b"], 3)).toBe(true)
  expect(showServiceColumn(["a"], 3)).toBe(false)
  expect(showServiceColumn([], 1)).toBe(false)
})

test("a finished one-shot job is Done, not trouble (T-20)", () => {
  const rows = serviceRows(
    [
      { name: "api", state: "running" },
      { name: "migrate", state: "exited", done: true },
      { name: "worker", state: "exited" },
    ],
    {},
  )
  expect(rows.map((r) => [r.name, r.word, r.trouble])).toEqual([
    ["worker", "Exited", true],
    ["api", "Running", false],
    ["migrate", "Done", false],
  ])
})

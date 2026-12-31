import { describe, expect, test } from "bun:test"
import { filterLines, isErrorLine, LogBuffer, splitNDJSON, timeKey } from "./logs"

describe("isErrorLine", () => {
  test.each([
    ["ERROR: relation missing", true],
    ["panic: runtime error: index out of range", true],
    ["upstream payments: connect refused", true],
    ["Traceback (most recent call last):", true],
    ["build finished with 0 errors", false],
    ["no errors found", false],
    ["GET /checkout 200 18ms", false],
    ["terror of the deep", false],
    ["0 errors, 1 fatal", true],
    ['{"severity_text":"INFO","body":"export failed: retrying"}', false],
    ['{"level":"error","msg":"db down"}', true],
    ['time=1 level=warn msg="request failed"', false],
    ["level=ERROR msg=boom", true],
  ])("%s", (text, want) => expect(isErrorLine(text)).toBe(want))
})

test("timeKey orders Docker's times", () => {
  expect(timeKey("2026-12-27T10:00:00Z") < timeKey("2026-12-27T10:00:00.1Z")).toBe(true)
  expect(timeKey("2026-12-27T10:00:00.5Z") > timeKey("2026-12-27T10:00:00.123Z")).toBe(true)
})

test("splitNDJSON keeps a partial line", () => {
  const { events, rest } = splitNDJSON('{"s":"a","m":"x"}\n{"k":"ping"}\n{"s":"b"')
  expect(events).toEqual([{ s: "a", m: "x" }, { k: "ping" }])
  expect(rest).toBe('{"s":"b"')
  expect(splitNDJSON("not json\n").events).toEqual([])
})

describe("LogBuffer", () => {
  test("sorts by time across services and keeps at most max", () => {
    const b = new LogBuffer(3)
    b.add({ s: "web", t: "2026-12-27T10:00:02Z", m: "w2" })
    b.add({ s: "web", t: "2026-12-27T10:00:04Z", m: "w4" })
    b.add({ s: "api", t: "2026-12-27T10:00:01Z", m: "a1" })
    b.add({ s: "api", t: "2026-12-27T10:00:03Z", m: "a3" })
    expect(b.lines.map((l) => l.text)).toEqual(["w2", "a3", "w4"])
    expect(b.dropped).toBe(1)
    expect(b.lastRaw).toBe("2026-12-27T10:00:04Z")
  })
  test("counts error lines per service, past what it drops, not repeats", () => {
    const b = new LogBuffer(2)
    b.add({ s: "api", t: "2026-12-27T10:00:01Z", m: "ERROR one" })
    b.add({ s: "api", t: "2026-12-27T10:00:02Z", m: "ok" })
    b.add({ s: "db", t: "2026-12-27T10:00:03Z", m: "FATAL two" })
    const before = b.errorsBy
    b.resume("Reconnected")
    b.add({ s: "db", t: "2026-12-27T10:00:03Z", m: "FATAL two" }) // a repeat from the resume
    b.add({ s: "web", t: "2026-12-27T10:00:04Z", m: "0 errors" })
    expect(b.errorsBy).toEqual({ api: 1, db: 1 })
    expect(b.errorsBy).toBe(before) // unchanged: the same object
    b.add({ s: "api", t: "2026-12-27T10:00:05Z", m: "panic: three" })
    expect(b.errorsBy).toEqual({ api: 2, db: 1 })
    expect(b.dropped).toBeGreaterThan(0)
  })
  test("drops what a resume sends again", () => {
    const b = new LogBuffer()
    b.add({ s: "web", t: "2026-12-27T10:00:01Z", m: "one" })
    b.add({ s: "api", t: "2026-12-27T10:00:02Z", m: "two" })
    b.resume("Reconnected")
    expect(b.add({ s: "web", t: "2026-12-27T10:00:01Z", m: "one" })).toBe(false)
    expect(b.add({ s: "api", t: "2026-12-27T10:00:02Z", m: "two" })).toBe(false)
    expect(b.add({ s: "web", t: "2026-12-27T10:00:02Z", m: "same time, new" })).toBe(true)
    expect(b.add({ s: "web", t: "2026-12-27T10:00:03Z", m: "three" })).toBe(true)
    expect(b.lines.map((l) => l.note ?? l.text)).toEqual(["one", "two", "Reconnected", "same time, new", "three"])
  })
  test("flags errors and filters", () => {
    const b = new LogBuffer()
    b.add({ s: "web", t: "2026-12-27T10:00:01Z", m: "ok" })
    b.add({ s: "db", t: "2026-12-27T10:00:02Z", m: "FATAL: password authentication failed" })
    b.add({ s: "api", t: "2026-12-27T10:00:03Z", m: "<script>alert(1)</script>" })
    expect(filterLines(b.lines, { svc: [], q: "", errors: true }).map((l) => l.service)).toEqual(["db"])
    expect(filterLines(b.lines, { svc: ["web", "api"], q: "", errors: false }).length).toBe(2)
    expect(filterLines(b.lines, { svc: [], q: "SCRIPT", errors: false })[0].service).toBe("api")
  })
})

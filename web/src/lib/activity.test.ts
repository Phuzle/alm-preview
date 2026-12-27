import { expect, test } from "bun:test"
import { ago, describe as words, duration, isShared, shortTarget, split, took, who } from "./activity"

test("describe", () => {
  expect(words({ kind: "wake", target: "shop/payments", outcome: "running" }, true)).toBe("Waking payments…")
  expect(words({ kind: "wake", target: "shop/payments", outcome: "ok" })).toBe("Woke shop/payments")
  expect(words({ kind: "remove", target: "shop/x", outcome: "failed" })).toBe("Couldn't remove shop/x")
  expect(words({ kind: "frobnicate", target: "a/b", outcome: "ok" })).toBe("Ran frobnicate on a/b")
  expect(shortTarget("keycloak")).toBe("keycloak")
  expect(words({ kind: "shared-restart", target: "keycloak", outcome: "running" })).toBe("Restarting shared service keycloak…")
  expect(words({ kind: "new-thing", target: "a/b", outcome: "failed", title: "Do the new thing" })).toBe("Failed: Do the new thing")
})

test("durations", () => {
  expect(duration(400)).toBe("0 s")
  expect(duration(2_000)).toBe("2 s")
  expect(duration(65_000)).toBe("1 min 5 s")
  expect(duration(120_000)).toBe("2 min")
  expect(duration(3_780_000)).toBe("1 h 3 min")
  const t0 = Date.parse("2026-12-27T10:00:00Z")
  expect(took({ started: "2026-12-27T10:00:00Z" }, t0 + 4_200)).toBe("4 s")
  expect(took({ started: "2026-12-27T10:00:00Z", finished: "2026-12-27T10:00:09Z" }, t0 + 99_000)).toBe("9 s")
  expect(ago("2026-12-27T10:00:00Z", t0 + 10_000)).toBe("just now")
  expect(ago("2026-12-27T10:00:00Z", t0 + 5 * 60_000)).toBe("5 min ago")
  expect(ago("2026-12-27T10:00:00Z", t0 + 3 * 3600_000)).toBe("3 h ago")
  expect(ago("2026-12-27T10:00:00Z", t0 + 72 * 3600_000)).toBe("3 days ago")
})

test("split and who", () => {
  const e = (id: string, outcome: string) => ({ id, kind: "stop", target: "a/b", who: "app", started: "", outcome })
  const s = split([e("1", "running"), e("2", "ok"), e("3", "failed")])
  expect(s.running.map((a) => a.id)).toEqual(["1"])
  expect(s.done.map((a) => a.id)).toEqual(["2", "3"])
  expect(split(null)).toEqual({ running: [], done: [] })
  expect(who("extension")).toBe("from the extension")
  expect(who("robot")).toBe("by robot")
  expect(isShared("shared-wake")).toBe(true)
  expect(isShared("start")).toBe(false)
})

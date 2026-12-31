import { expect, test } from "bun:test"
import {
  action,
  activityPath,
  ago,
  choices,
  describe as words,
  duration,
  filterActivity,
  isShared,
  kindLabel,
  readFilter,
  shortTarget,
  split,
  took,
  who,
} from "./activity"
import type { Activity } from "./api-types"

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

const act = (id: string, kind: string, target: string, outcome: string, started: string): Activity => ({ id, kind, target, outcome, started, who: "app" })

test("action is the verb alone", () => {
  expect(action({ kind: "wake", outcome: "running" })).toBe("Waking")
  expect(action({ kind: "wake", outcome: "ok" })).toBe("Woke")
  expect(action({ kind: "sleep", outcome: "failed" })).toBe("Couldn't put to sleep")
  expect(action({ kind: "use", outcome: "ok" })).toBe("Switched")
  expect(action({ kind: "shared-restart", outcome: "ok" })).toBe("Restarted")
  expect(action({ kind: "import", outcome: "ok", title: "Import a dump" })).toBe("Import a dump")
  expect(action({ kind: "import", outcome: "ok" })).toBe("import")
})

test("kindLabel", () => {
  expect(kindLabel("wake")).toBe("Wake")
  expect(kindLabel("use")).toBe("Switch")
  expect(kindLabel("shared-sleep")).toBe("Shared service: sleep")
  expect(kindLabel("shared")).toBe("Shared service: change")
})

test("filters read from the URL and keep running entries first, then newest", () => {
  const f = readFilter(new URLSearchParams("kind=wake&preview=shop%2Fa&failed=1"))
  expect(f).toEqual({ kind: "wake", preview: "shop/a", failed: true })
  expect(readFilter(new URLSearchParams(""))).toEqual({ kind: "", preview: "", failed: false })
  const all = [
    act("1", "wake", "shop/a", "ok", "2026-12-29T10:00:00Z"),
    act("2", "wake", "shop/a", "failed", "2026-12-29T11:00:00Z"),
    act("3", "stop", "shop/b", "running", "2026-12-29T09:00:00Z"),
    act("4", "wake", "shop/b", "ok", "2026-12-29T12:00:00Z"),
  ]
  expect(filterActivity(all, { kind: "", preview: "", failed: false }).map((a) => a.id)).toEqual(["3", "4", "2", "1"])
  expect(filterActivity(all, f).map((a) => a.id)).toEqual(["2"])
  expect(filterActivity(all, { kind: "wake", preview: "", failed: false }).map((a) => a.id)).toEqual(["4", "2", "1"])
  expect(filterActivity(null, f)).toEqual([])
  expect(choices(all)).toEqual({ kinds: ["stop", "wake"], previews: ["shop/a", "shop/b"] })
})

test("activityPath opens the row", () => {
  expect(activityPath("a b")).toBe("/activity?a=a%20b")
})

test("service actions name the service and its preview", () => {
  expect(words({ kind: "service-stop", target: "shop/checkout", title: "sessions-db", outcome: "ok" })).toBe("Stopped sessions-db of shop/checkout")
  expect(words({ kind: "service-remove", target: "shop/checkout", title: "sessions-db", outcome: "running" })).toBe(
    "Removing sessions-db's container from shop/checkout…",
  )
  expect(words({ kind: "service-restart", target: "shop/checkout", title: "api", outcome: "failed" }, true)).toBe("Couldn't restart api of checkout")
  expect(action({ kind: "service-remove", outcome: "ok", title: "sessions-db" })).toBe("Removed sessions-db's container")
  expect(action({ kind: "service-stop", outcome: "running", title: "api" })).toBe("Stopping api")
  expect(kindLabel("service-restart")).toBe("One service: restart")
})

test("data-delete names the volume", () => {
  expect(words({ kind: "data-delete", target: "pv-shop-old-cart_db", outcome: "ok" })).toBe("Deleted volume pv-shop-old-cart_db")
  expect(action({ kind: "data-delete", outcome: "failed" })).toBe("Couldn't delete volume")
  expect(kindLabel("data-delete")).toBe("Delete data")
})

test("leftovers-remove names the preview (T-20)", () => {
  expect(words({ kind: "leftovers-remove", target: "shop/checkout", outcome: "ok" })).toBe("Removed leftover containers of shop/checkout")
  expect(action({ kind: "leftovers-remove", outcome: "running" })).toBe("Removing leftover containers")
  expect(kindLabel("leftovers-remove")).toBe("Remove leftovers")
})

test("Doctor's fixes (T-22): trust names the preview, gc stands alone", () => {
  expect(words({ kind: "trust", target: "shop/main", outcome: "ok" })).toBe("Approved the manifest of shop/main")
  expect(words({ kind: "gc", target: "gc", outcome: "running" })).toBe("Removing previews whose folder or branch is gone…")
  expect(action({ kind: "trust", outcome: "ok" })).toBe("Approved the manifest")
  expect(kindLabel("gc")).toBe("Remove gone previews")
})

test("a hook run again names itself", () => {
  const a = { kind: "hook-rerun", target: "sso/main", title: "Run on_attach of keycloak for shop/a again" }
  expect(words({ ...a, outcome: "running" })).toBe("Running on_attach of keycloak for shop/a again…")
  expect(words({ ...a, outcome: "ok" })).toBe("Ran on_attach of keycloak for shop/a again")
  expect(words({ ...a, outcome: "failed" })).toBe("on_attach of keycloak for shop/a failed again")
  expect(action({ ...a, outcome: "running" })).toBe("Running on_attach of keycloak for shop/a again")
  expect(kindLabel("hook-rerun")).toBe("Run a hook again")
})

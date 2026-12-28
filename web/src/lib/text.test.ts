import { expect, test } from "bun:test"
import { middle } from "./text"

test("middle keeps short values whole", () => {
  expect(middle("hello.localhost", 32)).toBe("hello.localhost")
})

test("middle cuts long values in the middle, to max characters", () => {
  const s = "notifications.storefront.shop.localhost"
  const m = middle(s, 24)
  expect(m.length).toBe(24)
  expect(m.startsWith("notifications")).toBe(true)
  expect(m.endsWith(".localhost")).toBe(true)
  expect(m).toContain("…")
})

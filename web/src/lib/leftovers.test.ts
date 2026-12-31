import { describe, expect, test } from "bun:test"
import { isLeftover, leftoverCount, leftoverLine, leftoverText } from "./leftovers"

describe("leftovers", () => {
  test("count", () => {
    expect(leftoverCount(1)).toBe("1 leftover container")
    expect(leftoverCount(2)).toBe("2 leftover containers")
  })
  test("one: names the container, says volumes stay", () => {
    const t = leftoverText("shop/checkout", [{ container: "pv-shop-checkout-migrate-1", why: "exited 1" }])
    expect(t.title).toBe("Remove pv-shop-checkout-migrate-1?")
    expect(t.body).toStartWith("It exited 1. This container of shop/checkout is removed")
    expect(t.body).toContain("logs go with it")
    expect(t.body).toContain("Named volumes and images stay")
    expect(t.body).toContain("shop/checkout")
    expect(t.button).toBe("Remove container")
  })
  test("one, not started by the latest up", () => {
    expect(leftoverText("a/b", [{ container: "c", why: "not started by the latest up" }]).body).toStartWith("The latest up didn't start it. This container")
    expect(leftoverText("a/b", [{ container: "c" }]).body).toStartWith("This container")
  })
  test("many: counts them", () => {
    const t = leftoverText("shop/checkout", [{ container: "a" }, { container: "b" }])
    expect(t.title).toBe("Remove 2 leftover containers?")
    expect(t.body).toStartWith("These containers of shop/checkout are removed")
    expect(t.button).toBe("Remove 2 containers")
  })
  test("line names each once with why", () => {
    expect(leftoverLine([{ container: "a", why: "exited 1" }, { container: "b" }])).toBe("2 leftover containers: a (exited 1), b")
  })
  test("isLeftover", () => {
    expect(isLeftover([{ container: "a" }], "a")).toBe(true)
    expect(isLeftover([{ container: "a" }], "b")).toBe(false)
    expect(isLeftover(undefined, "a")).toBe(false)
    expect(isLeftover([{ container: "a" }], undefined)).toBe(false)
  })
})

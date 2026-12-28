import { expect, test } from "bun:test"
import { shortcutFor, typing } from "./shortcuts"

const ev = (key: string, over: Partial<{ metaKey: boolean; ctrlKey: boolean; altKey: boolean; target: unknown }> = {}) =>
  ({
    key,
    metaKey: false,
    ctrlKey: false,
    altKey: false,
    target: null as EventTarget | null,
    ...over,
  }) as Parameters<typeof shortcutFor>[0]

test("keys", () => {
  expect(shortcutFor(ev("/"), true)).toBe("search")
  expect(shortcutFor(ev("n"), true)).toBe("new")
  expect(shortcutFor(ev("N"), true)).toBe("new")
  expect(shortcutFor(ev("?"), true)).toBe("help")
  expect(shortcutFor(ev("x"), true)).toBeNull()
})

test("off, modifiers and typing", () => {
  expect(shortcutFor(ev("/"), false)).toBeNull()
  expect(shortcutFor(ev("n", { metaKey: true }), true)).toBeNull()
  expect(shortcutFor(ev("n", { ctrlKey: true }), true)).toBeNull()
  const input = { tagName: "INPUT" } as unknown as EventTarget
  expect(typing(input)).toBe(true)
  expect(shortcutFor(ev("n", { target: input }), true)).toBeNull()
  expect(typing({ tagName: "DIV", isContentEditable: true } as unknown as EventTarget)).toBe(true)
  expect(typing({ tagName: "BUTTON" } as unknown as EventTarget)).toBe(false)
})

test("jump works everywhere, list keys only when not typing", () => {
  const input = { tagName: "INPUT" } as unknown as EventTarget
  expect(shortcutFor(ev("k", { metaKey: true }), true)).toBe("jump")
  expect(shortcutFor(ev("k", { ctrlKey: true, target: input }), false)).toBe("jump")
  expect(shortcutFor(ev("k", { metaKey: true, altKey: true }), true)).toBeNull()
  expect(shortcutFor(ev("j"), true)).toBe("down")
  expect(shortcutFor(ev("k"), true)).toBe("up")
  expect(shortcutFor(ev("o"), true)).toBe("open")
  expect(shortcutFor(ev("j", { target: input }), true)).toBeNull()
})

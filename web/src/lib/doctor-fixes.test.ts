import { describe, expect, test } from "bun:test"
import { deletionLine, gcText, trimDiff, trustText } from "./doctor-fixes"

describe("trustText", () => {
  test("counts changed lines against the base", () => {
    const t = trustText({
      id: "shop/main",
      manifest: "/code/shop/.alm/preview.yml",
      base: "the last approved copy",
      lines: [
        { op: " ", text: "a" },
        { op: "-", text: "b" },
        { op: "+", text: "c" },
      ],
    })
    expect(t.title).toBe("Approve shop/main's manifest?")
    expect(t.body).toStartWith("2 lines changed since the last approved copy.")
    expect(t.body).toContain("as alm pv trust does")
  })
  test("no base: all of it", () => {
    expect(trustText({ id: "a/b", manifest: "/m", base: "", lines: [{ op: "+", text: "x" }] }).body).toStartWith("No earlier approved copy")
  })
})

test("trimDiff keeps changes with context and marks gaps", () => {
  const ls = "abcdefghij".split("").map((t) => ({ op: " ", text: t }))
  ls[5] = { op: "+", text: "F" }
  const got = trimDiff(ls, 1)
  expect(got.map((l) => (l ? l.text : "…"))).toEqual(["e", "F", "g"])
  ls[0] = { op: "-", text: "A" }
  expect(trimDiff(ls, 1).map((l) => (l ? l.text : "…"))).toEqual(["A", "b", "…", "e", "F", "g"])
  expect(trimDiff([{ op: " ", text: "x" }])).toEqual([{ op: " ", text: "x" }])
})

test("deletionLine counts by kind with data size", () => {
  expect(
    deletionLine({
      items: [
        { kind: "container", name: "a" },
        { kind: "container", name: "b" },
        { kind: "link", name: "l" },
        { kind: "volume", name: "v", bytes: 1_600_000_000 },
      ],
    }),
  ).toBe("2 containers, 1 link, 1 volume (1.6 GB of data)")
  expect(deletionLine({ items: [] })).toBe("nothing left in Docker")
})

test("gcText", () => {
  const t = gcText({
    previews: [
      { id: "a/b", volumes: true, items: [] },
      { id: "a/c", volumes: true, items: [] },
    ],
    bytes: 2_000_000_000,
  })
  expect(t.title).toBe("Remove 2 previews whose folder or branch is gone?")
  expect(t.body).toContain("2.0 GB of data")
  expect(t.body).toContain("can't be got back")
  expect(t.button).toBe("Remove 2 and their data")
  expect(gcText({ previews: [{ id: "a/b", volumes: true, items: [] }], bytes: 0 }).button).toBe("Remove it and its data")
})

test("gcText says which run and are stopped first", () => {
  const one = gcText({ previews: [{ id: "a/b", volumes: true, items: [], running: true }], bytes: 0 })
  expect(one.body).toContain("It is running: it is stopped first.")
  expect(one.button).toBe("Stop and remove it and its data")
  const some = gcText({
    previews: [
      { id: "a/b", volumes: true, items: [], running: true },
      { id: "a/c", volumes: true, items: [] },
    ],
    bytes: 0,
  })
  expect(some.body).toContain("1 of them are running: those are stopped first.")
  expect(some.button).toBe("Stop 1 and remove 2 and their data")
})

test("trustText notes override checksums and the next up's question", () => {
  const t = trustText({ id: "a/b", manifest: "/m.yml", base: "", lines: [], overrides: true })
  expect(t.body).toContain("override files show only as checksums")
  expect(t.body).toContain("If the next up finds a different manifest")
  expect(trustText({ id: "a/b", manifest: "/m.yml", base: "", lines: [] }).body).not.toContain("checksums")
})

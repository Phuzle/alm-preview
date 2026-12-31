import { expect, test } from "bun:test"
import type { RemovePlan } from "./api-types"
import { buttonLabel, countData, formatBytes, groups, keptLine, sizeOf } from "./remove"

const base: RemovePlan = {
  id: "shop/a",
  data: false,
  hash: "h",
  bytes: 0,
  warnings: [],
  kept: [{ kind: "volume", name: "v" }],
  items: [
    { kind: "container", name: "c1" },
    { kind: "container", name: "c2" },
    { kind: "container", name: "c3" },
    { kind: "link", name: "https://a.shop.localhost" },
  ],
}

test("keep data", () => {
  expect(buttonLabel(base)).toBe("Remove 3 containers, keep data")
  expect(buttonLabel({ ...base, items: [{ kind: "container", name: "c" }] })).toBe("Remove 1 container, keep data")
  expect(buttonLabel({ ...base, items: [] })).toBe("Remove its record, keep data")
})

test("delete data", () => {
  const items = [...base.items!, { kind: "volume", name: "v", size: "1.9GB", bytes: 1.9e9 }, { kind: "image", name: "i", size: "100MB", bytes: 1e8 }]
  expect(buttonLabel({ ...base, data: true, items, bytes: 2e9 })).toBe("Remove 3 containers and delete 2.0 GB")
  // Sizes Docker didn't give: count instead of a wrong total.
  const unsized = [...base.items!, { kind: "volume", name: "v" }, { kind: "volume", name: "w" }]
  expect(buttonLabel({ ...base, data: true, items: unsized })).toBe("Remove 3 containers and delete 2 volumes")
  expect(buttonLabel({ ...base, data: true, items: [...unsized, { kind: "image", name: "i", bytes: 5e6 }], bytes: 5e6 })).toBe(
    "Remove 3 containers and delete 2 volumes and 1 image (at least 5 MB)",
  )
  expect(buttonLabel({ ...base, data: true })).toBe("Remove 3 containers (no data to delete)")
})

test("bytes", () => {
  expect(formatBytes(2.04e9)).toBe("2.0 GB")
  expect(formatBytes(120e6)).toBe("120 MB")
  expect(formatBytes(512)).toBe("512 B")
})

test("groups in order", () => {
  const g = groups([
    { kind: "volume", name: "v" },
    { kind: "weird", name: "x" },
    { kind: "container", name: "c" },
    { kind: "link", name: "l" },
  ])
  expect(g.map((x) => x.title)).toEqual(["Containers", "Addresses", "Volumes", "weird"])
  expect(groups(null)).toEqual([])
})

test("kept", () => {
  expect(
    keptLine([
      { kind: "volume", name: "v" },
      { kind: "image", name: "i" },
    ]),
  ).toBe("Kept: 1 volume and 1 image, so its data is there if it comes back.")
  expect(keptLine([])).toBe("It has no volumes or images to keep.")
})

test("count data", () => {
  expect(
    countData([
      { kind: "volume", name: "a" },
      { kind: "volume", name: "b" },
      { kind: "image", name: "i" },
      { kind: "container", name: "c" },
    ]),
  ).toBe("2 volumes and 1 image")
})

test("sizeOf: one format, from bytes when known", () => {
  expect(sizeOf({ size: "2.283GB", bytes: 2283000000 })).toBe("2.3 GB")
  expect(sizeOf({ size: "32.88kB" })).toBe("32.88kB")
  expect(sizeOf(undefined)).toBe("")
})

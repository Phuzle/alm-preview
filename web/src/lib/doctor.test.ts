import { expect, test } from "bun:test"
import { byCause, byPreview, troubleCount, type Finding } from "./doctor"

const f = (cause: string, status: "warn" | "fail", ids: string[]): Finding => ({
  cause,
  title: cause,
  status,
  why: "",
  fix: "",
  previews: ids.map((id) => ({ id, detail: `${cause} on ${id}` })),
})
const fs = [f("gone", "warn", ["a", "b"]), f("hook", "fail", ["b"]), f("trust", "warn", ["c"])]

test("byCause: failures first, then the most previews", () => {
  expect(byCause(fs).map((x) => x.cause)).toEqual(["hook", "gone", "trust"])
  expect(byCause(undefined)).toEqual([])
})

test("byPreview: worst first, each with its findings", () => {
  const p = byPreview(fs)
  expect(p.map((x) => [x.id, x.status, x.items.length])).toEqual([
    ["b", "fail", 2],
    ["a", "warn", 1],
    ["c", "warn", 1],
  ])
  expect(p[0].items.map((i) => i.touch.detail)).toEqual(["hook on b", "gone on b"])
})

test("troubleCount counts findings and machine checks that aren't ok", () => {
  expect(troubleCount(undefined)).toBe(0)
  expect(
    troubleCount({
      checked: "",
      findings: fs,
      machine: [
        { name: "Docker", status: "ok", detail: "" },
        { name: "compose", status: "warn", detail: "" },
      ],
    }),
  ).toBe(4)
})

import { expect, test } from "bun:test"
import { byCause, byPreview, troubleCount, type Finding } from "./doctor"

const f = (cause: string, status: "warn" | "fail", ids: string[], gone = false): Finding => ({
  cause,
  title: cause,
  status,
  why: "",
  fix: "",
  previews: ids.map((id) => ({ id, detail: `${cause} on ${id}`, gone })),
})
const fs = [f("gone", "warn", ["a", "b"]), f("hook", "fail", ["b"]), f("trust", "warn", ["c"]), f("orphan", "warn", ["pv-old"], true)]

test("byCause: failures first, then the most previews", () => {
  expect(byCause(fs).map((x) => x.cause)).toEqual(["hook", "gone", "orphan", "trust"])
  expect(byCause(undefined)).toEqual([])
  expect(byCause(null)).toEqual([])
})

test("byPreview: worst first, each with its findings", () => {
  const p = byPreview(fs)
  expect(p.map((x) => [x.id, x.status, x.items.length, x.gone])).toEqual([
    ["b", "fail", 2, false],
    ["a", "warn", 1, false],
    ["c", "warn", 1, false],
    ["pv-old", "warn", 1, true],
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
        { name: "docker", status: "ok", detail: "" },
        { name: "docker compose", status: "warn", detail: "" },
      ],
    }),
  ).toBe(5)
})

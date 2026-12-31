import { expect, test } from "bun:test"
import { choicesWith, minutes, ownSleep, projectChoices, sleepFor, sleepLabel } from "./settings"

test("sleep labels", () => {
  expect(sleepLabel("off")).toBe("Never")
  expect(sleepLabel("2h")).toBe("After 2 h idle")
  expect(sleepLabel("1h30m")).toBe("After 1 h 30 min idle")
  expect(sleepLabel("45m")).toBe("After 45 min idle")
  expect(sleepLabel("2h0m0s")).toBe("After 2 h idle")
  expect(sleepLabel("soon")).toBe("soon")
  expect(minutes("1h30m")).toBe(90)
  expect(minutes("<b>")).toBeNull()
})

test("a value set with the CLI is offered too", () => {
  expect(choicesWith("2h").length).toBe(7)
  const c = choicesWith("90m")
  expect(c.at(-1)).toEqual({ value: "90m", label: "After 1 h 30 min idle" })
})

test("a project's autosleep says where it comes from", () => {
  const a = { default: "2h", projects: { shop: "off", sso: "90m" } }
  expect(sleepFor(a, "shop")).toEqual({ value: "off", own: true })
  expect(sleepFor(a, "docs")).toEqual({ value: "2h", own: false })
  expect(sleepFor({ default: "off", projects: null }, "docs")).toEqual({ value: "off", own: false })
  expect(projectChoices(a, "docs")[0]).toEqual({ value: "default", label: "Default: After 2 h idle" })
  expect(projectChoices(a, "sso").at(-1)).toEqual({ value: "90m", label: "After 1 h 30 min idle" })
  expect(ownSleep(a)).toEqual([
    { project: "shop", label: "Never" },
    { project: "sso", label: "After 1 h 30 min idle" },
  ])
})

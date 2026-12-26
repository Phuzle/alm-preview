import { describe, expect, it } from "vitest";
import { newer, shouldReload } from "../src/lib/version";

describe("newer", () => {
  it("compares dotted numbers", () => {
    expect(newer("0.6.0", "0.5.9")).toBe(true);
    expect(newer("0.10.0", "0.9.0")).toBe(true);
    expect(newer("0.6.0", "0.6.0")).toBe(false);
    expect(newer("0.5.0", "0.6.0")).toBe(false);
    expect(newer(undefined, "0.1.0")).toBe(false);
  });
});

describe("shouldReload", () => {
  it("reloads an unpacked build when the folder is newer", () => {
    expect(shouldReload({ running: "0.6.0", onDisk: "0.6.1" })).toBe(true);
  });
  it("leaves the store build to Chrome", () => {
    expect(shouldReload({ updateUrl: "https://clients2.google.com/service/update2/crx", running: "0.6.0", onDisk: "0.6.1" })).toBe(false);
  });
  it("does nothing when the folder isn't newer or unknown", () => {
    expect(shouldReload({ running: "0.6.1", onDisk: "0.6.1" })).toBe(false);
    expect(shouldReload({ running: "0.6.1" })).toBe(false);
  });
  it("reloads once per version", () => {
    expect(shouldReload({ running: "0.6.0", onDisk: "0.6.1", reloadedFor: "0.6.1" })).toBe(false);
  });
});

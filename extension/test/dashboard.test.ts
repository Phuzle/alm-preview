import { describe, expect, it } from "vitest";
import { dashboardTab, dashboardURL } from "../src/lib/dashboard";

describe("dashboardURL", () => {
  it("keeps exact paths", () => {
    expect(dashboardURL("/p/shop/checkout/logs")).toBe("https://preview.localhost/p/shop/checkout/logs");
    expect(dashboardURL("/?f=failing")).toBe("https://preview.localhost/?f=failing");
  });
  it("refuses other hosts", () => {
    expect(dashboardURL("//evil.example/x")).toBe("https://preview.localhost/");
    expect(dashboardURL("https://evil.example/")).toBe("https://preview.localhost/");
    expect(dashboardURL(undefined)).toBe("https://preview.localhost/");
  });
});

describe("dashboardTab", () => {
  const t = (id: number, windowId: number, lastAccessed: number, url = "https://preview.localhost/") => ({ id, windowId, lastAccessed, url });
  it("opens a new tab when none is open", () => {
    expect(dashboardTab([], new Set())).toBeUndefined();
    expect(dashboardTab([t(1, 1, 5, "https://shop.localhost/")], new Set())).toBeUndefined();
  });
  it("prefers the focused window, then the tab used last", () => {
    const tabs = [t(1, 1, 10), t(2, 2, 5), t(3, 2, 7)];
    expect(dashboardTab(tabs, new Set(), 2)?.id).toBe(3);
    expect(dashboardTab(tabs, new Set(), 9)?.id).toBe(1);
  });
  it("leaves a busy tab alone", () => {
    const tabs = [t(1, 1, 10), t(2, 1, 5)];
    expect(dashboardTab(tabs, new Set([1]), 1)?.id).toBe(2);
    expect(dashboardTab(tabs, new Set([1, 2]), 1)).toBeUndefined();
  });
  it("doesn't match a look-alike host", () => {
    expect(dashboardTab([t(1, 1, 1, "https://preview.localhost.evil/")], new Set())).toBeUndefined();
  });
});

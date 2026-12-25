import { describe, expect, it } from "vitest";
import {
  badgeFor,
  bannerText,
  byProject,
  findHost,
  headerRules,
  health,
  hostnameOf,
  mergeMemory,
  publicURL,
  switchTargets,
  type Snapshot,
} from "../src/lib/state";

const snap: Snapshot = {
  previews: [
    { id: "shop/checkout", project: "shop", dir: "/w/checkout", branch: "feat/checkout", commit: "a1b2c3d4e5", state: "running", current: true, memory: "40MiB",
      urls: { web: "https://checkout.shop.localhost", api: "https://api.checkout.shop.localhost" } },
    { id: "shop/payments", project: "shop", dir: "/w/payments", branch: "payments", commit: "ffff000", state: "stopped", current: false,
      urls: { web: "https://payments.shop.localhost" } },
    { id: "shop/old", project: "shop", dir: "/w/old", state: "down (data kept)", current: false, urls: {} },
    { id: "sso/main", project: "sso", dir: "/w/sso", state: "unhealthy (1)", current: false, urls: { keycloak: "https://main.sso.localhost" } },
  ],
  hosts: [
    { host: "api.checkout.shop.localhost", id: "shop/checkout", project: "shop", slug: "checkout", service: "api" },
    { host: "checkout.shop.localhost", id: "shop/checkout", project: "shop", slug: "checkout", service: "web", public: true },
    { host: "shop.localhost", id: "shop/checkout", project: "shop", slug: "checkout", service: "web", public: true, current: true },
    { host: "payments.shop.localhost", id: "shop/payments", project: "shop", slug: "payments", service: "web", public: true },
  ],
  routes: [
    { id: "r1", host: "shop.localhost", host_of: "current", header: { name: "X-Preview", value: "payments" }, target: "shop/payments", target_service: "web", project: "shop", live: true },
    { id: "r2", host: "shop.localhost", host_of: "current", path: "/api", target: "shop/payments", target_service: "api", project: "shop", live: true },
    { id: "r3", host: "shop.localhost", host_of: "current", cookie: { name: "pv", value: "x" }, target: "shop/payments", target_service: "web", project: "shop", live: true },
  ],
};

describe("hostnames", () => {
  it("reads http(s) hostnames only, without port, lower case", () => {
    expect(hostnameOf("https://Checkout.Shop.localhost:8443/x?y")).toBe("checkout.shop.localhost");
    expect(hostnameOf("chrome://extensions")).toBeUndefined();
    expect(hostnameOf("not a url")).toBeUndefined();
    expect(hostnameOf(undefined)).toBeUndefined();
  });
  it("finds the exact host, not a parent", () => {
    expect(findHost(snap, "api.checkout.shop.localhost")?.service).toBe("api");
    expect(findHost(snap, "x.api.checkout.shop.localhost")).toBeUndefined();
  });
});

describe("badge", () => {
  it("shows the slug and health colour", () => {
    const b = badgeFor(snap, "https://checkout.shop.localhost/cart", undefined)!;
    expect(b.text).toBe("chec");
    expect(b.color).toBe("#1a7f37");
    expect(b.title).toContain("shop/checkout (web)");
    expect(b.title).toContain("feat/checkout · a1b2c3d · running");
  });
  it("names the fixed address", () => {
    expect(badgeFor(snap, "https://shop.localhost/", undefined)!.title).toContain("shop.localhost → shop/checkout");
  });
  it("shows a per-tab backend in its own colour", () => {
    const b = badgeFor(snap, "https://shop.localhost/", { host: "shop.localhost", name: "X-Preview", value: "payments", target: "shop/payments", ruleId: 1 })!;
    expect(b.text).toBe("paym");
    expect(b.color).toBe("#8250df");
    expect(b.title).toContain("X-Preview: payments → shop/payments");
  });
  it("is empty for other sites", () => {
    expect(badgeFor(snap, "https://example.com/", undefined)).toBeNull();
    expect(badgeFor(undefined, "https://shop.localhost/", undefined)).toBeNull();
  });
});

describe("banner", () => {
  it("is slug · branch · commit", () => {
    expect(bannerText(snap.hosts[1], snap.previews[0])).toBe("checkout · feat/checkout · a1b2c3d");
    expect(bannerText(snap.hosts[2], snap.previews[0])).toBe("checkout (current) · feat/checkout · a1b2c3d");
  });
});

describe("lists", () => {
  it("maps states to health", () => {
    expect(health("running")).toBe("ok");
    expect(health("unhealthy (1)")).toBe("bad");
    expect(health("failed, running")).toBe("bad");
    expect(health("partial (1/2 running)")).toBe("warn");
    expect(health("stopped")).toBe("off");
    expect(health("down (data kept)")).toBe("off");
    expect(health("sleeping")).toBe("sleep");
    expect(health("sleeping (waking)")).toBe("warn");
  });
  it("groups by project in order", () => {
    expect(byProject(snap.previews).map((g) => [g.project, g.rows.length])).toEqual([["shop", 3], ["sso", 1]]);
  });
  it("picks the public URL", () => {
    expect(publicURL(snap.previews[0])).toBe("https://checkout.shop.localhost");
    expect(publicURL(snap.previews[2])).toBeUndefined();
  });
  it("keeps memory across live updates", () => {
    const live = { ...snap, previews: snap.previews.map((r) => ({ ...r, memory: undefined })) };
    expect(mergeMemory(live, snap).previews[0].memory).toBe("40MiB");
    expect(mergeMemory(live, undefined).previews[0].memory).toBeUndefined();
  });
});

describe("switching", () => {
  it("offers header-only rules on the host", () => {
    expect(headerRules(snap, "shop.localhost").map((r) => r.id)).toEqual(["r1"]);
    expect(headerRules(snap, "checkout.shop.localhost")).toEqual([]);
  });
  it("offers other live previews of the project without a rule", () => {
    const cur = findHost(snap, "shop.localhost");
    expect(switchTargets(snap, cur).map((r) => r.id)).toEqual([]); // payments has r1, old is down
    const own = findHost(snap, "checkout.shop.localhost");
    expect(switchTargets(snap, own).map((r) => r.id)).toEqual(["shop/payments"]);
  });
});

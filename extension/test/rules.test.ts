import { describe, expect, it } from "vitest";
import { buildRule, dropTab, headerOf, hostRegex, nextRuleId, reconcile, setHeader, type TabState } from "../src/lib/rules";

const hdr = (value: string) => ({ name: "X-Preview", value, target: `shop/${value}` });

describe("rule building", () => {
  it("matches the exact host on any port and scheme, not subdomains", () => {
    const re = new RegExp(hostRegex("shop.localhost"));
    expect(re.test("https://shop.localhost/")).toBe(true);
    expect(re.test("https://shop.localhost:8443/app.js")).toBe(true);
    expect(re.test("wss://shop.localhost/ws")).toBe(true);
    expect(re.test("https://api.shop.localhost/")).toBe(false);
    expect(re.test("https://shopxlocalhost/")).toBe(false);
    expect(re.test("https://shop.localhost.evil.com/")).toBe(false);
  });
  it("is a session rule scoped to one tab that sets the header", () => {
    const r = buildRule(42, { host: "shop.localhost", name: "X-Preview", value: "b", target: "shop/b", ruleId: 7 });
    expect(r.id).toBe(7);
    expect(r.condition.tabIds).toEqual([42]);
    expect(r.condition.resourceTypes).toContain("main_frame");
    expect(r.condition.resourceTypes).toContain("script");
    expect(r.condition.resourceTypes).toContain("websocket");
    expect(r.action).toEqual({ type: "modifyHeaders", requestHeaders: [{ header: "X-Preview", operation: "set", value: "b" }] });
  });
});

describe("tab state", () => {
  it("adds, replaces and clears one tab's header", () => {
    let s: TabState = {};
    let c = setHeader(s, 1, "shop.localhost", hdr("b"));
    expect(c.remove).toEqual([]);
    expect(c.add.map((r) => r.id)).toEqual([1]);
    s = c.state;
    c = setHeader(s, 1, "shop.localhost", hdr("c"));
    expect(c.remove).toEqual([1]);
    expect(c.add[0].id).toBe(2);
    expect(c.add[0].action.requestHeaders[0].value).toBe("c");
    s = c.state;
    expect(headerOf(s, 1, "shop.localhost")?.target).toBe("shop/c");
    c = setHeader(s, 1, "shop.localhost", null);
    expect(c.remove).toEqual([2]);
    expect(c.add).toEqual([]);
    expect(c.state).toEqual({});
  });
  it("keeps tabs and hosts apart", () => {
    let s = setHeader({}, 1, "shop.localhost", hdr("b")).state;
    s = setHeader(s, 2, "shop.localhost", hdr("c")).state;
    s = setHeader(s, 1, "other.localhost", hdr("d")).state;
    expect(nextRuleId(s)).toBe(4);
    expect(headerOf(s, 2, "shop.localhost")?.value).toBe("c");
    expect(headerOf(s, 1, "shop.localhost")?.value).toBe("b");
    const c = dropTab(s, 1);
    expect(c.remove.sort()).toEqual([1, 3]);
    expect(Object.keys(c.state)).toEqual(["2"]);
  });
  it("does not change the state it was given", () => {
    const s = setHeader({}, 1, "shop.localhost", hdr("b")).state;
    const before = JSON.stringify(s);
    setHeader(s, 1, "shop.localhost", null);
    dropTab(s, 1);
    expect(JSON.stringify(s)).toBe(before);
  });
  it("reconciles with the browser's session rules", () => {
    let s = setHeader({}, 1, "shop.localhost", hdr("b")).state; // rule 1
    s = setHeader(s, 2, "shop.localhost", hdr("c")).state; // rule 2
    // Browser restarted: no session rules, tab 2 is gone. Rule 9 is stray.
    const c = reconcile(s, [9], [1, 5]);
    expect(c.remove).toEqual([9]);
    expect(c.add.map((r) => r.id)).toEqual([1]);
    expect(Object.keys(c.state)).toEqual(["1"]);
    // Nothing to do when they agree.
    const ok = reconcile(c.state, [1], [1]);
    expect(ok.add).toEqual([]);
    expect(ok.remove).toEqual([]);
  });
});

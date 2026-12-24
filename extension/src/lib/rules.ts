// Per-tab backend switching: one declarativeNetRequest session rule per tab
// and hostname, adding the routing header `pv route --header` matches. Pure
// functions over a plain state object, so they can be tested in Node.

import type { TabHeader } from "./state";

/** TabState is every tab's headers: tab ID → hostname → header. */
export type TabState = Record<string, Record<string, TabHeader>>;

/** The resource types a rule covers: everything the tab loads. */
export const ALL_TYPES = [
  "main_frame",
  "sub_frame",
  "stylesheet",
  "script",
  "image",
  "font",
  "object",
  "xmlhttprequest",
  "ping",
  "csp_report",
  "media",
  "websocket",
  "webtransport",
  "webbundle",
  "other",
] as const;

// Matches chrome.declarativeNetRequest.Rule without needing the chrome types
// in tests.
export interface DNRRule {
  id: number;
  priority: number;
  action: {
    type: "modifyHeaders";
    requestHeaders: { header: string; operation: "set"; value: string }[];
  };
  condition: {
    tabIds: number[];
    regexFilter: string;
    resourceTypes: string[];
  };
}

export function escapeRegex(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/** hostRegex matches exactly this hostname, any port, http or https: not its
 * subdomains (a preview's other services are subdomains of its public one). */
export function hostRegex(host: string): string {
  return `^(https|http|wss|ws)://${escapeRegex(host)}(:[0-9]+)?/`;
}

export function buildRule(tabId: number, h: TabHeader): DNRRule {
  return {
    id: h.ruleId,
    priority: 1,
    action: {
      type: "modifyHeaders",
      requestHeaders: [{ header: h.name, operation: "set", value: h.value }],
    },
    condition: {
      tabIds: [tabId],
      regexFilter: hostRegex(h.host),
      resourceTypes: [...ALL_TYPES],
    },
  };
}

/** nextRuleId is one more than any rule ID in use (session rule IDs start at 1). */
export function nextRuleId(state: TabState): number {
  let max = 0;
  for (const hosts of Object.values(state)) {
    for (const h of Object.values(hosts)) max = Math.max(max, h.ruleId);
  }
  return max + 1;
}

export interface Change {
  state: TabState;
  add: DNRRule[];
  remove: number[];
}

/** setHeader sets (or with header null, clears) the header a tab sends to a
 * hostname. */
export function setHeader(
  state: TabState,
  tabId: number,
  host: string,
  header: { name: string; value: string; target: string } | null,
): Change {
  const next: TabState = structuredClone(state);
  const key = String(tabId);
  const hosts = next[key] ?? {};
  const old = hosts[host];
  const remove = old ? [old.ruleId] : [];
  const add: DNRRule[] = [];
  if (header) {
    const h: TabHeader = { host, ...header, ruleId: nextRuleId(state) };
    hosts[host] = h;
    add.push(buildRule(tabId, h));
  } else {
    delete hosts[host];
  }
  if (Object.keys(hosts).length) next[key] = hosts;
  else delete next[key];
  return { state: next, add, remove };
}

/** dropTab forgets a closed tab and its rules. */
export function dropTab(state: TabState, tabId: number): Change {
  const next: TabState = structuredClone(state);
  const hosts = next[String(tabId)] ?? {};
  delete next[String(tabId)];
  return { state: next, add: [], remove: Object.values(hosts).map((h) => h.ruleId) };
}

/** reconcile makes the browser's session rules match state: rules nobody
 * knows about go, and state's rules come back (the browser keeps session
 * rules across service worker restarts, but not across its own). Tabs that
 * are gone are dropped. */
export function reconcile(state: TabState, sessionRuleIds: number[], liveTabs: number[]): Change {
  const next: TabState = {};
  const live = new Set(liveTabs.map(String));
  for (const [tab, hosts] of Object.entries(state)) {
    if (live.has(tab)) next[tab] = structuredClone(hosts);
  }
  const want = new Map<number, DNRRule>();
  for (const [tab, hosts] of Object.entries(next)) {
    for (const h of Object.values(hosts)) want.set(h.ruleId, buildRule(Number(tab), h));
  }
  const have = new Set(sessionRuleIds);
  return {
    state: next,
    remove: sessionRuleIds.filter((id) => !want.has(id)),
    add: [...want.values()].filter((r) => !have.has(r.id)),
  };
}

export function headerOf(state: TabState, tabId: number | undefined, host: string | undefined): TabHeader | undefined {
  if (tabId === undefined || !host) return undefined;
  return state[String(tabId)]?.[host];
}

// The service worker: keeps a recent snapshot for the badge and banner, and
// owns the per-tab header rules.

import { Api } from "./lib/api";
import { dashboardTab, dashboardURL, DASHBOARD, pageBusy } from "./lib/dashboard";
import { dropTab, headerOf, reconcile, setHeader, type Change, type TabState } from "./lib/rules";
import { badgeFor, findHost, findRow, hostnameOf, type Snapshot } from "./lib/state";
import { shouldReload } from "./lib/version";
import type { Message } from "./messages";

const FRESH_MS = 5000;
let snap: Snapshot | undefined;
let snapAt = 0;
let loading: Promise<Snapshot | undefined> | undefined;

async function token(): Promise<string | undefined> {
  const { token } = await chrome.storage.local.get("token");
  return token as string | undefined;
}

async function snapshot(force = false): Promise<Snapshot | undefined> {
  if (!force && snap && Date.now() - snapAt < FRESH_MS) return snap;
  if (loading) return loading;
  checkForUpdate();
  loading = (async () => {
    const t = await token();
    if (!t) return undefined;
    try {
      const api = new Api(t);
      snap = await api.snapshot(false);
      snapAt = Date.now();
      syncBanner(api);
    } catch {
      // Keep the last one; the badge goes stale rather than blank.
    }
    return snap;
  })().finally(() => (loading = undefined));
  return loading;
}

// The page banner follows the dashboard's Settings (stored by the service);
// banner.ts reads the copy in chrome.storage.
async function syncBanner(api: Api) {
  try {
    const { banner } = await api.settings();
    if (typeof banner !== "boolean") return;
    const cur = await chrome.storage.local.get("banner");
    if (cur.banner !== banner) await chrome.storage.local.set({ banner });
  } catch {
    // An older service has no settings: keep the extension's own switch.
  }
}

// ---- updating the unpacked build ----

// An unpacked copy is loaded from the folder alm-preview refreshes on every
// plugin update; reloading picks up the new files. The store build is left to
// Chrome.
const UPDATE_CHECK_MS = 5 * 60 * 1000;
let updateCheckedAt = 0;

async function checkForUpdate() {
  if (Date.now() - updateCheckedAt < UPDATE_CHECK_MS) return;
  updateCheckedAt = Date.now();
  const m = chrome.runtime.getManifest() as chrome.runtime.Manifest & { update_url?: string };
  if (m.update_url) return;
  try {
    const h = await new Api(undefined).health();
    const { reloadedFor } = await chrome.storage.local.get("reloadedFor");
    if (shouldReload({ updateUrl: m.update_url, running: m.version, onDisk: h.extension, reloadedFor: reloadedFor as string | undefined })) {
      await chrome.storage.local.set({ reloadedFor: h.extension });
      chrome.runtime.reload();
    }
  } catch {
    // The service isn't running; try again later.
  }
}

// ---- per-tab headers ----

async function tabState(): Promise<TabState> {
  const { tabs } = await chrome.storage.session.get("tabs");
  return (tabs as TabState) ?? {};
}

// Changes are applied one at a time so two quick clicks can't race.
let queue: Promise<unknown> = Promise.resolve();
function serial<T>(fn: () => Promise<T>): Promise<T> {
  const p = queue.then(fn, fn);
  queue = p.catch(() => undefined);
  return p;
}

async function apply(c: Change) {
  await chrome.declarativeNetRequest.updateSessionRules({
    removeRuleIds: c.remove,
    addRules: c.add as chrome.declarativeNetRequest.Rule[],
  });
  await chrome.storage.session.set({ tabs: c.state });
}

async function reconcileRules() {
  await serial(async () => {
    const rules = await chrome.declarativeNetRequest.getSessionRules();
    const tabs = await chrome.tabs.query({});
    await apply(reconcile(await tabState(), rules.map((r) => r.id), tabs.map((t) => t.id!).filter(Boolean)));
  });
}

chrome.tabs.onRemoved.addListener((tabId) => {
  serial(async () => apply(dropTab(await tabState(), tabId)));
});

// ---- badge ----

async function updateBadge(tabId: number, url?: string) {
  const s = await snapshot();
  const host = hostnameOf(url);
  const b = badgeFor(s, url, headerOf(await tabState(), tabId, host));
  await chrome.action.setBadgeText({ tabId, text: b?.text ?? "" });
  if (b) {
    await chrome.action.setBadgeBackgroundColor({ tabId, color: b.color });
    await chrome.action.setBadgeTextColor?.({ tabId, color: "#ffffff" });
  }
  await chrome.action.setTitle({ tabId, title: b ? `alm-preview\n${b.title}` : "alm-preview" });
}

async function updateAllBadges() {
  for (const t of await chrome.tabs.query({})) {
    if (t.id !== undefined) updateBadge(t.id, t.url).catch(() => undefined);
  }
}

chrome.tabs.onActivated.addListener(async ({ tabId }) => {
  const t = await chrome.tabs.get(tabId).catch(() => undefined);
  if (t) updateBadge(tabId, t.url).catch(() => undefined);
});
chrome.tabs.onUpdated.addListener((tabId, info, tab) => {
  if (info.url || info.status === "complete") updateBadge(tabId, tab.url).catch(() => undefined);
});

chrome.runtime.onStartup.addListener(() => {
  // ---- the dashboard ----

// Reuses an open dashboard tab (navigated to the exact page, then focused)
// unless a dialog is open or something is typed there; else a new tab.
async function openDashboard(path: string | undefined) {
  const url = dashboardURL(path);
  const tabs = await chrome.tabs.query({ url: DASHBOARD + "/*" });
  const busy = new Set<number>();
  await Promise.all(
    tabs.map(async (t) => {
      if (t.id === undefined || t.discarded) return;
      try {
        const [r] = await chrome.scripting.executeScript({ target: { tabId: t.id }, func: pageBusy });
        if (r?.result) busy.add(t.id);
      } catch {
        // Still loading or not scriptable: nothing typed there yet.
      }
    }),
  );
  const win = await chrome.windows.getLastFocused().catch(() => undefined);
  const tab = dashboardTab(tabs, busy, win?.id);
  if (tab?.id !== undefined) {
    await chrome.tabs.update(tab.id, { url, active: true });
    if (tab.windowId !== undefined) await chrome.windows.update(tab.windowId, { focused: true });
    return { reused: tab.id };
  }
  const created = await chrome.tabs.create({ url });
  return { created: created.id };
}

reconcileRules();
  checkForUpdate();
});
chrome.runtime.onInstalled.addListener(() => {
  // ---- the dashboard ----

// Reuses an open dashboard tab (navigated to the exact page, then focused)
// unless a dialog is open or something is typed there; else a new tab.
async function openDashboard(path: string | undefined) {
  const url = dashboardURL(path);
  const tabs = await chrome.tabs.query({ url: DASHBOARD + "/*" });
  const busy = new Set<number>();
  await Promise.all(
    tabs.map(async (t) => {
      if (t.id === undefined || t.discarded) return;
      try {
        const [r] = await chrome.scripting.executeScript({ target: { tabId: t.id }, func: pageBusy });
        if (r?.result) busy.add(t.id);
      } catch {
        // Still loading or not scriptable: nothing typed there yet.
      }
    }),
  );
  const win = await chrome.windows.getLastFocused().catch(() => undefined);
  const tab = dashboardTab(tabs, busy, win?.id);
  if (tab?.id !== undefined) {
    await chrome.tabs.update(tab.id, { url, active: true });
    if (tab.windowId !== undefined) await chrome.windows.update(tab.windowId, { focused: true });
    return { reused: tab.id };
  }
  const created = await chrome.tabs.create({ url });
  return { created: created.id };
}

reconcileRules();
  updateAllBadges();
});

// ---- messages from the popup and the banner ----

chrome.runtime.onMessage.addListener((msg: Message, sender, reply) => {
  handle(msg, sender).then(reply, (e) => reply({ error: String(e?.message ?? e) }));
  return true; // answer asynchronously
});

async function handle(msg: Message, sender: chrome.runtime.MessageSender): Promise<unknown> {
  switch (msg.type) {
    case "page-info": {
      // From the banner: what is this page, and should the banner show?
      const { banner } = await chrome.storage.local.get("banner");
      const tabId = sender.tab?.id;
      const host = hostnameOf(sender.tab?.url ?? msg.url);
      const s = await snapshot();
      const info = findHost(s, host);
      return {
        show: Boolean(banner) && Boolean(info),
        info,
        row: info ? findRow(s, info.id) : undefined,
        header: headerOf(await tabState(), tabId, host),
      };
    }
    case "tab-headers":
      return (await tabState())[String(msg.tabId)] ?? {};
    case "set-header":
      return serial(async () => {
        await apply(setHeader(await tabState(), msg.tabId, msg.host, msg.header));
        const t = await chrome.tabs.get(msg.tabId).catch(() => undefined);
        if (t) await updateBadge(msg.tabId, t.url);
        return { ok: true };
      });
    case "snapshot":
      // The popup has a newer one: badges follow it.
      snap = msg.snapshot;
      snapAt = Date.now();
      await updateAllBadges();
      return { ok: true };
    case "open-dashboard":
      return openDashboard(msg.path);
    case "refresh":
      await snapshot(true);
      await updateAllBadges();
      return { ok: true };
  }
}

// ---- the dashboard ----

// Reuses an open dashboard tab (navigated to the exact page, then focused)
// unless a dialog is open or something is typed there; else a new tab.
async function openDashboard(path: string | undefined) {
  const url = dashboardURL(path);
  const tabs = await chrome.tabs.query({ url: DASHBOARD + "/*" });
  const busy = new Set<number>();
  await Promise.all(
    tabs.map(async (t) => {
      if (t.id === undefined || t.discarded) return;
      try {
        const [r] = await chrome.scripting.executeScript({ target: { tabId: t.id }, func: pageBusy });
        if (r?.result) busy.add(t.id);
      } catch {
        // Still loading or not scriptable: nothing typed there yet.
      }
    }),
  );
  const win = await chrome.windows.getLastFocused().catch(() => undefined);
  const tab = dashboardTab(tabs, busy, win?.id);
  if (tab?.id !== undefined) {
    await chrome.tabs.update(tab.id, { url, active: true });
    if (tab.windowId !== undefined) await chrome.windows.update(tab.windowId, { focused: true });
    return { reused: tab.id };
  }
  const created = await chrome.tabs.create({ url });
  return { created: created.id };
}

reconcileRules();
